package server

import (
	"errors"
	"github.com/wifi504/easy-deploy/backend/internal/fileops"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

type uploadPlanItem struct {
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
}

type uploadPlanTarget struct {
	Path              string `json:"path"`
	Target            string `json:"target,omitempty"`
	Revision          string `json:"revision,omitempty"`
	ExistingDirectory bool   `json:"existingDirectory,omitempty"`
	Skipped           bool   `json:"skipped,omitempty"`
}

type uploadPlanInput struct {
	Directory string             `json:"directory"`
	Items     []uploadPlanItem   `json:"items"`
	Strategy  fileops.Strategy   `json:"strategy"`
	Conflicts []fileops.Conflict `json:"conflicts"`
}

func (m *fileManager) planUpload(c *gin.Context) {
	root, err := os.OpenRoot(m.base)
	if err != nil {
		writeFileError(c, err)
		return
	}
	defer root.Close()
	planFileUpload(c, managedConflictFiles(root), writeFileError)
}

func planFileUpload(c *gin.Context, existing fileops.Files, writeError func(*gin.Context, error)) {
	var input uploadPlanInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if c.ShouldBindJSON(&input) != nil || len(input.Items) == 0 || len(input.Items) > 20000 ||
		checkConflictStrategy(input.Strategy) != nil {
		writeError(c, fs.ErrInvalid)
		return
	}
	directory, err := existing.Stat(input.Directory)
	if err != nil || !directory.Mode.IsDir() {
		writeError(c, errors.Join(err, errFileType))
		return
	}
	found := make([]fileops.Conflict, 0)
	plans := make([]uploadPlanTarget, 0, len(input.Items))
	parents := make(map[string]uploadPlanTarget, len(input.Items))
	newParents := make(map[string]bool)
	reserved := make(map[string]bool, len(input.Items))
	for _, item := range input.Items {
		if !fs.ValidPath(item.Path) || item.Path == "." || strings.Contains(item.Path, "\\") || reserved[path.Join(input.Directory, item.Path)] {
			writeError(c, fs.ErrInvalid)
			return
		}
		reserved[path.Join(input.Directory, item.Path)] = true
	}
	sort.SliceStable(input.Items, func(i, j int) bool {
		return strings.Count(input.Items[i].Path, "/") < strings.Count(input.Items[j].Path, "/")
	})
	allowed := fileops.Approvals(input.Conflicts)
	for _, item := range input.Items {
		parent := path.Dir(item.Path)
		target := path.Join(input.Directory, item.Path)
		plan := uploadPlanTarget{Path: item.Path, Target: target}
		if parent != "." {
			entry, ok := parents[parent]
			if !ok {
				writeError(c, fs.ErrInvalid)
				return
			}
			plan.Target = path.Join(entry.Target, path.Base(item.Path))
			plan.Skipped = entry.Skipped
		}
		if !plan.Skipped && !newParents[parent] {
			current, err := existing.Stat(plan.Target)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				writeError(c, err)
				return
			}
			if err == nil {
				from := fileops.Entry{}
				if item.Directory {
					from.Mode = fs.ModeDir
				}
				conflict := fileops.Conflict{Path: plan.Target, Kind: fileops.ConflictType(from, current), Revision: current.Revision}
				found = append(found, conflict)
				if item.Directory && conflict.Kind == "incompatible" {
					newParents[item.Path] = true
				}
				switch input.Strategy {
				case fileops.Rename:
					for i := 1; ; i++ {
						name := fileops.NumberedPath(plan.Target, item.Directory, i)
						_, err := existing.Stat(name)
						if errors.Is(err, fs.ErrNotExist) && !reserved[name] {
							plan.Target = name
							reserved[name] = true
							break
						}
						if err != nil && !errors.Is(err, fs.ErrNotExist) {
							writeError(c, err)
							return
						}
					}
				case fileops.Skip:
					plan.Skipped = true
				case fileops.Overwrite:
					if allowed[conflict.Path] != conflict || conflict.Kind == "incompatible" {
						plan.Skipped = true
					} else if item.Directory {
						plan.ExistingDirectory = true
					} else {
						plan.Revision = conflict.Revision
					}
				}
			}
		}
		if item.Directory {
			parents[item.Path] = plan
			newParents[item.Path] = newParents[item.Path] || newParents[parent]
			if plan.Target != target {
				newParents[item.Path] = true
			}
		}
		plans = append(plans, plan)
	}
	c.JSON(http.StatusOK, gin.H{"conflicts": found, "items": plans})
}
