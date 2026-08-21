// Package config loads the brain's configuration from a YAML file.
//
// Everything the brain needs to reach another system lives here — never in code, and never in
// environment variables unless a platform leaves no alternative.
package config

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Config is the whole of the brain's configuration.
type Config struct {
	Immich Immich `yaml:"immich"`
}

// Immich describes both transports to the photo library: the database we read metadata from and
// the HTTP API we fetch bytes from (and fall back to when the database is unavailable).
type Immich struct {
	DB  DB  `yaml:"db"`
	API API `yaml:"api"`
}

// DB is the read-only connection to Immich's PostgreSQL.
type DB struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Database string `yaml:"database"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
}

// API is Immich's HTTP interface.
type API struct {
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
}

// DSN renders the database connection string. The session is pinned read-only here as well as on
// the role, so a misconfigured deployment that points at a privileged user still cannot write.
func (d DB) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(d.User, d.Password),
		Host:   d.Host + ":" + strconv.Itoa(d.Port),
		Path:   "/" + d.Database,
	}
	q := url.Values{}
	q.Set("default_transaction_read_only", "on")
	q.Set("application_name", "chromatrope-brain")
	u.RawQuery = q.Encode()
	return u.String()
}

// Load reads and validates a configuration file.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo in a key should fail loudly, not be silently ignored
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	if cfg.Immich.DB.Port == 0 {
		cfg.Immich.DB.Port = 5432
	}
	if cfg.Immich.DB.Database == "" {
		cfg.Immich.DB.Database = "immich"
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	switch {
	case c.Immich.DB.Host == "":
		return fmt.Errorf("immich.db.host is required")
	case c.Immich.DB.User == "":
		return fmt.Errorf("immich.db.user is required")
	}
	return nil
}
