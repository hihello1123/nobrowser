package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"

	"dialup-bbs/internal/i18n"
)

// Config holds runtime configuration for the dialup-bbs server.
type Config struct {
	Addr               string
	HostKeyPath        string
	DBPath             string
	IPHashSecret       string
	ReportThreshold    int
	BanHours           int
	AdminUsers         []string
	OperatorContact    string
	AuditLogEnabled    bool
	AuditEncKey        string
	AuditRetentionDays int
	MaxConnsPerIP      int
	DefaultLang        string
}

// Load reads optional .env values without overriding existing OS environment
// variables, then builds a Config with sensible defaults.
func Load() Config {
	loadDotEnv(".env")

	admins := envCSV("BBS_ADMIN_USERS")
	if owner := strings.ToLower(strings.TrimSpace(os.Getenv("BBS_OWNER_ADMIN"))); owner != "" {
		admins = []string{owner}
	} else if len(admins) > 1 {
		// Enforce single owner admin.
		admins = admins[:1]
	}

	return Config{
		Addr:               envString("BBS_ADDR", ":2222"),
		HostKeyPath:        envString("BBS_HOST_KEY_PATH", "./data/ssh_host_key"),
		DBPath:             envString("BBS_DB_PATH", "./data/bbs.db"),
		IPHashSecret:       envString("BBS_IP_HASH_SECRET", "dev-secret-change-me"),
		ReportThreshold:    envInt("BBS_REPORT_THRESHOLD", 3),
		BanHours:           envInt("BBS_BAN_HOURS", 24),
		AdminUsers:         admins,
		OperatorContact:    envString("BBS_OPERATOR_CONTACT", "operator@example.com"),
		AuditLogEnabled:    envBool("BBS_AUDIT_LOG_ENABLED", false),
		AuditEncKey:        strings.TrimSpace(os.Getenv("BBS_AUDIT_ENC_KEY")),
		AuditRetentionDays: envInt("BBS_AUDIT_RETENTION_DAYS", 90),
		MaxConnsPerIP:      envInt("BBS_MAX_CONNS_PER_IP", 5),
		DefaultLang:        i18n.Normalize(envString("BBS_DEFAULT_LANG", i18n.DefaultLang)),
	}
}

// IsAdmin reports whether username matches the sole configured owner admin.
func (c Config) IsAdmin(username string) bool {
	u := strings.ToLower(strings.TrimSpace(username))
	if u == "" || len(c.AdminUsers) == 0 {
		return false
	}
	return u == c.AdminUsers[0]
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if key == "" {
			continue
		}
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envCSV(key string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	var out []string
	for _, p := range parts {
		item := strings.ToLower(strings.TrimSpace(p))
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}
