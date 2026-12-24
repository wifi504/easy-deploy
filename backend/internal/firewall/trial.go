package firewall

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const trialDuration = 3 * time.Minute

type Trial struct {
	ID       string    `json:"id"`
	Deadline time.Time `json:"deadline"`
}

type command struct {
	Tool string
	Args []string
}

type step struct {
	Forward command
	Reverse command
	Field   string
	Before  string
	After   string
}

type trialRecord struct {
	Trial
	Steps       []step
	Started     int
	AuditID     int64
	AuditDetail string
	Candidate   *NativeProfile
}

type Manager struct {
	dir       string
	run       probeCommand
	panelPort int
}

func NewManager(dir string, panelPort int) *Manager {
	return &Manager{dir: dir, run: runCommand, panelPort: panelPort}
}

func (m *Manager) file() string {
	return filepath.Join(m.dir, "firewall-trial.json")
}

func (m *Manager) read() (trialRecord, error) {
	var record trialRecord
	data, err := os.ReadFile(m.file())
	if errors.Is(err, os.ErrNotExist) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	if err == nil && (record.ID == "" || record.Started < 0 || record.Started > len(record.Steps)) {
		err = errors.New("防火墙试用变更记录无效")
	}
	return record, err
}

func (m *Manager) save(record trialRecord) error {
	return writeJSON(m.dir, m.file(), record)
}

func writeJSON(dir, target string, value any) error {
	file, err := os.CreateTemp(dir, ".firewall-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(value)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), target)
}

func (m *Manager) Pending() (Trial, error) {
	record, err := m.read()
	return record.Trial, err
}

func (m *Manager) begin(ctx context.Context, steps []step, auditID int64, detail string, candidate *NativeProfile) (Trial, error) {
	if len(steps) == 0 && candidate == nil {
		return Trial{}, errors.New("没有需要应用的变更")
	}
	current, err := m.read()
	if err != nil || current.ID != "" {
		return Trial{}, errors.New("请先确认或回退当前防火墙试用变更")
	}
	binary, err := os.Executable()
	if err != nil {
		return Trial{}, err
	}
	record := trialRecord{
		Trial: Trial{ID: strings.ToLower(rand.Text()), Deadline: time.Now().Add(trialDuration)},
		Steps: steps, AuditID: auditID, AuditDetail: detail, Candidate: candidate,
	}
	if err := m.save(record); err != nil {
		return Trial{}, err
	}
	timer := fmt.Sprintf("%ds", int(trialDuration/time.Second))
	if _, err := m.run(ctx, "systemd-run", "--unit=easy-deploy-firewall-"+record.ID,
		"--on-active="+timer, "--setenv=HOME="+filepath.Dir(m.dir), "--timer-property=AccuracySec=1s", "--property=Restart=on-failure",
		"--property=RestartSec=10s", "--", binary, "firewall-rollback", record.ID); err != nil {
		return Trial{}, errors.Join(errors.New("无法安排独立回退，防火墙未修改"), os.Remove(m.file()))
	}
	for i, item := range record.Steps {
		current, err := m.observe(ctx, item.Field)
		if err == nil && current != item.Before {
			err = errors.New("防火墙配置已发生变化，请刷新后重试")
		}
		if err == nil && item.Forward.Tool == "ufw-coexist" {
			err = m.verifyUFWCoexistPlan(ctx, item.Forward.Args)
		}
		if err == nil {
			record.Started = i + 1
			err = m.save(record)
			if err != nil {
				record.Started = i
			}
		}
		if err == nil {
			err = m.execute(ctx, item.Forward)
		}
		if err == nil {
			current, err = m.observe(ctx, item.Field)
			if err == nil && current != item.After {
				err = errors.New("无法确认防火墙变更生效")
			}
		}
		if err != nil {
			recovery, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			if rollbackErr := m.rollback(recovery, record); rollbackErr != nil {
				return Trial{}, errors.Join(err, rollbackErr)
			}
			return Trial{}, errors.Join(err, os.Remove(m.file()))
		}
	}
	return record.Trial, nil
}

func (m *Manager) rollback(ctx context.Context, record trialRecord) error {
	for record.Started > 0 {
		item := record.Steps[record.Started-1]
		current, err := m.observe(ctx, item.Field)
		if err != nil {
			return err
		}
		switch current {
		case item.Before:
			// 启用可能在 UFW 报 active 之前已改变部分内核规则或配置。
			if item.Reverse.Tool == "ufw-coexist" {
				if err := m.execute(ctx, item.Reverse); err != nil {
					return err
				}
			}
		case item.After:
			if err := m.execute(ctx, item.Reverse); err != nil {
				return err
			}
			current, err := m.observe(ctx, item.Field)
			if err != nil || current != item.Before {
				return errors.Join(errors.New("无法确认防火墙回退完成"), err)
			}
		default:
			return fmt.Errorf("防火墙配置已被其他操作修改，无法回退 %s", item.Field)
		}
		record.Started--
		if err := m.save(record); err != nil {
			return err
		}
	}
	return nil
}

// Finish 在同一个跨进程锁内确认或撤销计划，已结束的定时任务可安全退出。
func (m *Manager) Finish(ctx context.Context, id string, keep bool, automatic bool, audit func(int64, string) error) error {
	unlock, err := lockTrial(ctx, m.file()+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	record, err := m.read()
	if err != nil {
		return err
	}
	if record.ID == "" || (id != "" && id != record.ID) {
		if automatic {
			return nil
		}
		return errors.New("没有匹配的防火墙试用变更")
	}
	if automatic && time.Now().Before(record.Deadline) {
		return nil
	}
	if record.Candidate != nil {
		current, err := m.Profile()
		if err != nil {
			return err
		}
		if profilesEqual(current, record.Candidate) {
			if err := audit(record.AuditID, record.AuditDetail+"（已确认）"); err != nil {
				return err
			}
			return os.Remove(m.file())
		}
	}
	if keep {
		if !time.Now().Before(record.Deadline) || record.Started != len(record.Steps) {
			return errors.New("试用变更已过期或尚未生效，无法确认")
		}
		seen := map[string]bool{}
		for _, item := range slices.Backward(record.Steps) {
			if seen[item.Field] {
				continue
			}
			seen[item.Field] = true
			current, err := m.observe(ctx, item.Field)
			if err != nil || current != item.After {
				return errors.New("防火墙状态发生变化，无法确认")
			}
		}
		if record.Candidate != nil {
			if err := m.saveProfile(ctx, *record.Candidate); err != nil {
				return err
			}
		}
		if err := audit(record.AuditID, record.AuditDetail+"（已确认）"); err != nil {
			return err
		}
		return os.Remove(m.file())
	}
	if err := m.rollback(ctx, record); err != nil {
		return errors.Join(err, audit(record.AuditID, record.AuditDetail+"（回退未完成）"))
	}
	result := "（已手动回退）"
	if automatic {
		result = "（已超时回退）"
	}
	if err := audit(record.AuditID, record.AuditDetail+result); err != nil {
		return err
	}
	return os.Remove(m.file())
}
