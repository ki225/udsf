package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadConfig(t *testing.T) {
	path := filepath.Join("..", "..", DefaultConfigPath)
	config, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.Configuration.SBI.Address() != "127.0.0.1:8000" || !*config.Logger.Enable {
		t.Fatalf("unexpected sample config: %+v", config)
	}
	sample, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, old, replacement, want string
	}{
		{"unknown key", "port: 8000", "prt: 8000", "field prt not found"},
		{"invalid address", "127.0.0.1", "::1", "must be an IPv4 address"},
		{"invalid port", "port: 8000", "port: 65536", "between 1 and 65535"},
		{"missing logger toggle", "  enable: true\n", "", "logger.enable must be set"},
		{"negative maximum TTL", "    port: 8000", "    port: 8000\n  recordExpiry:\n    maxTTL: -1s", "zero or positive"},
		{"callback origin with path", "    port: 8000", "    port: 8000\n  recordExpiry:\n    callbackOrigins: ['http://127.0.0.1:9000/callback']", "origins without paths"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "udsfcfg.yaml")
			normalized := strings.ReplaceAll(string(sample), "\r\n", "\n")
			data := strings.Replace(normalized, test.old, test.replacement, 1)
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadConfig(path); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}
