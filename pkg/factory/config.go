package factory

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"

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
	SBI SBI `yaml:"sbi"`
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
