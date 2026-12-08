package model

import "time"

type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Revision    int    `json:"revision"`
}
type Connection struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Token    string `json:"token,omitempty"`
	HasToken bool   `json:"has_token"`
	Revision int    `json:"revision"`
}
type Variable struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Secret   bool   `json:"secret"`
	HasValue bool   `json:"has_value,omitempty"`
}
type Service struct {
	ID               string     `json:"id"`
	ProjectID        string     `json:"project_id"`
	Name             string     `json:"name"`
	Environment      string     `json:"environment"`
	Revision         int        `json:"revision"`
	ConnectionID     string     `json:"connection_id"`
	Owner            string     `json:"owner"`
	PackageType      string     `json:"package_type"`
	Package          string     `json:"package"`
	File             string     `json:"file"`
	Version          string     `json:"version"`
	VersionRule      string     `json:"version_rule"`
	Automatic        bool       `json:"automatic"`
	Interval         int        `json:"interval"`
	Variables        []Variable `json:"variables"`
	Target           string     `json:"target"`
	StaticHealthURL  string     `json:"static_health_url"`
	StaticHealthFile string     `json:"static_health_file"`
	Current          *Snapshot  `json:"current,omitempty"`
	LastCheck        time.Time  `json:"last_check"`
	NextCheck        time.Time  `json:"next_check"`
	CheckError       string     `json:"check_error"`
	NeedsAttention   bool       `json:"needs_attention"`
}
type Snapshot struct {
	Version     string    `json:"version"`
	Digest      string    `json:"digest"`
	ContainerID string    `json:"container_id,omitempty"`
	Revision    int       `json:"revision"`
	RunID       string    `json:"run_id"`
	At          time.Time `json:"at"`
}
type Run struct {
	RetryAt        time.Time  `json:"retry_at"`
	ID             string     `json:"id"`
	ServiceID      string     `json:"service_id"`
	ProjectID      string     `json:"project_id"`
	Name           string     `json:"name"`
	Version        string     `json:"version"`
	Digest         string     `json:"digest"`
	Trigger        string     `json:"trigger"`
	Status         string     `json:"status"`
	Phase          string     `json:"phase"`
	Error          string     `json:"error"`
	Warning        string     `json:"warning"`
	NeedsAttention bool       `json:"needs_attention"`
	Created        time.Time  `json:"created"`
	Started        time.Time  `json:"started"`
	Finished       time.Time  `json:"finished"`
	ServerName     string     `json:"server_name"`
	InstanceID     string     `json:"instance_id"`
	Config         Service    `json:"config"`
	OriginalConfig *Service   `json:"original_config,omitempty"`
	Connection     Connection `json:"connection"`
	Reload         []string   `json:"reload"`
	Previous       *Snapshot  `json:"previous,omitempty"`
	Committed      bool       `json:"committed"`
}
type Settings struct {
	ServerName    string   `json:"server_name"`
	InstanceID    string   `json:"instance_id"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Concurrency   int      `json:"concurrency"`
	NginxReload   []string `json:"nginx_reload"`
	RetentionDays int      `json:"retention_days"`
	Revision      int      `json:"revision"`
}
type Workflow struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	ConnectionID string    `json:"connection_id"`
	Owner        string    `json:"owner"`
	Repository   string    `json:"repository"`
	Workflow     string    `json:"workflow"`
	Branch       string    `json:"branch"`
	Enabled      bool      `json:"enabled"`
	Interval     int       `json:"interval"`
	Baseline     bool      `json:"baseline"`
	Revision     int       `json:"revision"`
	LastError    string    `json:"last_error"`
	NextCheck    time.Time `json:"next_check"`
}
type Log struct {
	ID      int64     `json:"id"`
	Scope   string    `json:"scope"`
	Owner   string    `json:"owner"`
	RunID   string    `json:"run_id"`
	Level   string    `json:"level"`
	Phase   string    `json:"phase"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}
type Event struct {
	ID       int64     `json:"id"`
	Type     string    `json:"type"`
	EntityID string    `json:"entity_id"`
	At       time.Time `json:"at"`
}
type Package struct {
	Name    string        `json:"name"`
	Type    string        `json:"type"`
	Version string        `json:"version"`
	Created time.Time     `json:"created_at"`
	Files   []PackageFile `json:"files,omitempty"`
}
type PackageFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
