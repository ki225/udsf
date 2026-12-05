package factory

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

const DefaultConfigPath = "config/udsfcfg.yaml"

type Config struct {
	Info          Info          `yaml:"info"`
	Configuration Configuration `yaml:"configuration"`
	Logger        Logger        `yaml:"logger"`
}

type Info struct {
	Version     string `yaml:"version"`
	Description string `yaml:"description"`
}

type Configuration struct {
	SBI          SBI          `yaml:"sbi"`
	RecordExpiry RecordExpiry `yaml:"recordExpiry"`
	Timer        TimerConfig  `yaml:"timer"`
}

type TimerConfig struct {
	CallbackOrigins []string `yaml:"callbackOrigins"`
}

type RecordExpiry struct {
	MaxTTL          time.Duration `yaml:"maxTTL"`
	CallbackOrigins []string      `yaml:"callbackOrigins"`
}

func (r RecordExpiry) validate() error {
	if r.MaxTTL < 0 {
		return errors.New("configuration.recordExpiry.maxTTL must be zero or positive")
	}
	return validateCallbackOrigins("configuration.recordExpiry.callbackOrigins", r.CallbackOrigins)
}

func validateCallbackOrigins(field string, origins []string) error {
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host {
			return fmt.Errorf("%s entries must be HTTP(S) origins without paths", field)
		}
	}
	return nil
}

type SBI struct {
	Scheme      string `yaml:"scheme"`
	BindingIPv4 string `yaml:"bindingIPv4"`
	Port        int    `yaml:"port"`
}

func (s SBI) Address() string {
	return net.JoinHostPort(s.BindingIPv4, strconv.Itoa(s.Port))
}

type Logger struct {
	Enable *bool  `yaml:"enable"`
	Level  string `yaml:"level"`
}

func ReadConfig(path string) (*Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%s must contain exactly one YAML document", path)
	}
	if err := config.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &config, nil
}

func (c Config) validate() error {
	if c.Info.Version != "1.0.0" {
		return errors.New("info.version must be 1.0.0")
	}
	sbi := c.Configuration.SBI
	if sbi.Scheme != "http" {
		return errors.New("configuration.sbi.scheme must be http")
	}
	addr, err := netip.ParseAddr(sbi.BindingIPv4)
	if err != nil || !addr.Is4() {
		return errors.New("configuration.sbi.bindingIPv4 must be an IPv4 address")
	}
	if sbi.Port < 1 || sbi.Port > 65535 {
		return errors.New("configuration.sbi.port must be between 1 and 65535")
	}
	if c.Logger.Enable == nil {
		return errors.New("logger.enable must be set")
	}
	if err := c.Configuration.RecordExpiry.validate(); err != nil {
		return err
	}
	if err := validateCallbackOrigins("configuration.timer.callbackOrigins", c.Configuration.Timer.CallbackOrigins); err != nil {
		return err
	}
	_, err = c.Logger.LogLevel()
	return err
}

func (l Logger) LogLevel() (slog.Level, error) {
	switch l.Level {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, errors.New("logger.level must be debug, info, warn or error")
	}
}
