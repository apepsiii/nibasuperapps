package config

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"

	"nibasuperapps/internal/version"
)

type AppConfig struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Paths    PathsConfig    `yaml:"paths"`
	Auth     AuthConfig     `yaml:"auth"`
	Log        LogConfig        `yaml:"log"`
	Weather    WeatherConfig    `yaml:"weather"`
	IslamicAPI IslamicAPIConfig `yaml:"islamic_api"`
}

type IslamicAPIConfig struct {
	BaseURL         string `yaml:"base_url"`
	APIKey          string `yaml:"api_key"`
	SholatKode      string `yaml:"sholat_kode"`
	Latitude        string `yaml:"latitude"`
	Longitude       string `yaml:"longitude"`
	CacheTTLMinutes int    `yaml:"cache_ttl_minutes"`
}

type WeatherConfig struct {
	APIKey  string `yaml:"openweather_api_key"`
	City    string `yaml:"city"`
	Country string `yaml:"country"`
}

type ServerConfig struct {
	Port   string `yaml:"port"`
	Host   string `yaml:"host"`
	Domain string `yaml:"domain"`
}

type LogConfig struct {
	Dir string `yaml:"dir"`
}

type DatabaseConfig struct {
	Driver   string `yaml:"driver"`
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Name     string `yaml:"name"`
	Path     string `yaml:"path"`
}

type PathsConfig struct {
	Upload  string `yaml:"upload"`
	Photo   string `yaml:"photo"`
	Signage string `yaml:"signage"`
	Audio   string `yaml:"audio"`
}

type AuthConfig struct {
	AdminUser     string `yaml:"admin_user"`
	AdminPass     string `yaml:"admin_password"`
	CookieName    string `yaml:"cookie_name"`
	SecretKey              string `yaml:"secret_key"`
	WebhookSecret          string `yaml:"webhook_secret"`
	WellbeingEncryptionKey string `yaml:"wellbeing_encryption_key"`
}

var (
	AppVersion string
	config     *AppConfig
	configPath = "config.yaml"
)

// Load loads the configuration from config.yaml on disk, falling back to
// config.example.yaml or built-in defaults if no config file exists.
// Optional yamlData may be passed for backwards compatibility.
func Load(yamlData ...[]byte) error {
	config = &AppConfig{}
	resolvedPath := GetConfigPath()

	// If default YAML bytes provided, start from that
	if len(yamlData) > 0 && len(yamlData[0]) > 0 {
		_ = yaml.Unmarshal(yamlData[0], config)
	}

	// 1. Check if config.yaml exists on disk
	if _, err := os.Stat(resolvedPath); err == nil {
		data, err := os.ReadFile(resolvedPath)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(data, config); err != nil {
			return err
		}
	} else if os.IsNotExist(err) {
		// 2. If config.yaml does not exist, check config.example.yaml
		examplePath := filepath.Join(filepath.Dir(resolvedPath), "config.example.yaml")
		if _, err := os.Stat(examplePath); os.IsNotExist(err) {
			examplePath = "config.example.yaml"
		}
		if exampleData, err := os.ReadFile(examplePath); err == nil {
			if err := yaml.Unmarshal(exampleData, config); err != nil {
				return err
			}
			if err := os.WriteFile(resolvedPath, exampleData, 0600); err != nil {
				return err
			}
		} else if len(yamlData) > 0 && len(yamlData[0]) > 0 {
			if err := os.WriteFile(resolvedPath, yamlData[0], 0600); err != nil {
				return err
			}
		} else {
			// 3. Otherwise generate default config file
			if err := createDefaultConfig(); err != nil {
				return err
			}
		}
	} else {
		return err
	}

	AppVersion = version.String()
	return nil
}

// InitConfig is the legacy entry point retained for compatibility. It reads
// config.yaml from disk, creating a default if missing. New code should
// prefer Load([]byte) with an embedded default.
func InitConfig() error {
	config = &AppConfig{}
	resolvedPath := GetConfigPath()

	if _, err := os.Stat(resolvedPath); os.IsNotExist(err) {
		if err := createDefaultConfig(); err != nil {
			return err
		}
	}

	data, err := os.ReadFile(resolvedPath)
	if err != nil {
		return err
	}

	if err := yaml.Unmarshal(data, config); err != nil {
		return err
	}

	AppVersion = version.String()

	return nil
}

func createDefaultConfig() error {
	defaultConfig := AppConfig{
		Server: ServerConfig{
			Port:   "8080",
			Host:   "0.0.0.0",
			Domain: "",
		},
		Database: DatabaseConfig{
			Driver: "sqlite",
			Path:   "./database.db",
		},
		Paths: PathsConfig{
			Upload:  "public/assets/audio",
			Photo:   "public/assets/photos",
			Signage: "public/assets/signage",
			Audio:   "public/assets/audio",
		},
		Auth: AuthConfig{
			AdminUser:  "admin",
			AdminPass:  "admin123",
			CookieName: "session_token",
			SecretKey:  "admin-secret-key-change-me",
		},
		Log: LogConfig{
			Dir: "logs",
		},
	}

	data, err := yaml.Marshal(defaultConfig)
	if err != nil {
		return err
	}

	*config = defaultConfig
	return os.WriteFile(GetConfigPath(), data, 0600)
}

func GetConfig() *AppConfig {
	if config == nil {
		InitConfig()
	}
	return config
}

func GetServerPort() string {
	if config != nil && config.Server.Port != "" {
		return config.Server.Port
	}
	return getEnv("SERVER_PORT", "8080")
}

func GetServerHost() string {
	if config != nil && config.Server.Host != "" {
		return config.Server.Host
	}
	return getEnv("SERVER_HOST", "0.0.0.0")
}

func GetDBConfig() DatabaseConfig {
	if config != nil {
		db := config.Database
		if db.Driver != "mysql" {
			db.Path = getEnv("DB_PATH", db.Path)
		}
		return db
	}
	return DatabaseConfig{
		Driver:   getEnv("DB_DRIVER", "sqlite"),
		Host:     getEnv("DB_HOST", "localhost"),
		Port:     getEnv("DB_PORT", "3306"),
		User:     getEnv("DB_USER", "root"),
		Password: getEnv("DB_PASSWORD", ""),
		Name:     getEnv("DB_NAME", "nibasuperapps"),
		Path:     getEnv("DB_PATH", "./database.db"),
	}
}

func (c *DatabaseConfig) GetDSN() string {
	if c.Driver == "mysql" {
		return c.User + ":" + c.Password + "@tcp(" + c.Host + ":" + c.Port + ")/" + c.Name + "?parseTime=true&charset=utf8mb4"
	}
	return c.Path
}

func IsMySQL() bool {
	db := GetDBConfig()
	return db.Driver == "mysql"
}

func GetPaths() PathsConfig {
	paths := PathsConfig{
		Upload:  "public/assets/audio",
		Photo:   "public/assets/photos",
		Signage: "public/assets/signage",
		Audio:   "public/assets/audio",
	}
	if config != nil {
		if config.Paths.Upload != "" {
			paths.Upload = config.Paths.Upload
		}
		if config.Paths.Photo != "" {
			paths.Photo = config.Paths.Photo
		}
		if config.Paths.Signage != "" {
			paths.Signage = config.Paths.Signage
		}
		if config.Paths.Audio != "" {
			paths.Audio = config.Paths.Audio
		}
	}
	paths.Upload = getEnv("UPLOAD_PATH", paths.Upload)
	paths.Photo = getEnv("PHOTO_PATH", paths.Photo)
	paths.Signage = getEnv("SIGNAGE_PATH", paths.Signage)
	paths.Audio = getEnv("AUDIO_PATH", paths.Audio)
	return paths
}

func GetAuth() AuthConfig {
	if config != nil {
		return config.Auth
	}
	return AuthConfig{
		AdminUser:  getEnv("ADMIN_USER", "admin"),
		AdminPass:  getEnv("ADMIN_PASSWORD", "admin123"),
		CookieName: getEnv("COOKIE_NAME", "session_token"),
		SecretKey:  getEnv("SECRET_KEY", "admin-secret-key-change-me"),
	}
}

// GetWebhookSecret returns the shared secret used to authenticate inbound
// WhatsApp webhook deliveries. An empty value means webhook verification is
// not configured and every webhook request must be rejected.
func GetWebhookSecret() string {
	if config != nil && config.Auth.WebhookSecret != "" {
		return config.Auth.WebhookSecret
	}
	return getEnv("WEBHOOK_SECRET", "")
}

// GetWellbeingEncryptionKey returns the 32-byte key (hex or base64) used for
// AES-256-GCM at-rest encryption of Tier 3 Wellbeing safeguarding notes.
// Env WELLBEING_ENCRYPTION_KEY takes precedence over config.yaml.
func GetWellbeingEncryptionKey() string {
	if envKey := os.Getenv("WELLBEING_ENCRYPTION_KEY"); envKey != "" {
		return envKey
	}
	if config != nil && config.Auth.WellbeingEncryptionKey != "" {
		return config.Auth.WellbeingEncryptionKey
	}
	return ""
}

func GetUploadPath() string {
	return GetPaths().Upload
}

func GetPhotoPath() string {
	return GetPaths().Photo
}

func GetSignagePath() string {
	return GetPaths().Signage
}

func GetAudioPath() string {
	return GetPaths().Audio
}

func GetLogDir() string {
	if config != nil && config.Log.Dir != "" {
		return config.Log.Dir
	}
	return getEnv("LOG_DIR", "logs")
}

// GetDomain returns the configured public domain (without scheme/port).
// Empty when not set — callers should fall back to building a URL from the
// request host so QR codes still work on LAN during setup.
func GetDomain() string {
	if config != nil {
		return config.Server.Domain
	}
	return ""
}

func GetAdminUser() string {
	return GetAuth().AdminUser
}

func GetAdminPass() string {
	return GetAuth().AdminPass
}

// UpdateAdminPassword persists a new admin password (bcrypt hash) to the
// in-memory config and rewrites only the admin_password line in config.yaml,
// preserving comments and all other settings. If config.yaml is missing, the
// full current config is marshaled to disk.
func UpdateAdminPassword(newHash string) error {
	if newHash == "" {
		return errors.New("password hash tidak boleh kosong")
	}
	if config != nil {
		config.Auth.AdminPass = newHash
	}
	resolvedPath := GetConfigPath()
	data, err := os.ReadFile(resolvedPath)
	if err != nil {
		if os.IsNotExist(err) {
			cfg := GetConfig()
			out, merr := yaml.Marshal(cfg)
			if merr != nil {
				return merr
			}
			return os.WriteFile(resolvedPath, out, 0600)
		}
		return err
	}
	re := regexp.MustCompile(`(?m)^([ \t]*admin_password[ \t]*:[ \t]*).*$`)
	if re.Match(data) {
		out := re.ReplaceAllStringFunc(string(data), func(m string) string {
			sub := re.FindStringSubmatch(m)
			if len(sub) == 2 {
				return sub[1] + newHash
			}
			return m
		})
		return os.WriteFile(resolvedPath, []byte(out), 0600)
	}
	// auth section exists but no admin_password key: append it after admin_user
	reUser := regexp.MustCompile(`(?m)^([ \t]*admin_user[ \t]*:[ \t]*).*$`)
	if reUser.Match(data) {
		out := reUser.ReplaceAllStringFunc(string(data), func(m string) string {
			return m + "\n  admin_password: " + newHash
		})
		return os.WriteFile(resolvedPath, []byte(out), 0600)
	}
	out, merr := yaml.Marshal(GetConfig())
	if merr != nil {
		return merr
	}
	return os.WriteFile(resolvedPath, out, 0600)
}

func GetCookieName() string {
	return GetAuth().CookieName
}

func GetSecretKey() string {
	return GetAuth().SecretKey
}

func GetConfigPath() string {
	if envPath := os.Getenv("CONFIG_PATH"); envPath != "" {
		return envPath
	}
	if configPath != "" {
		if _, err := os.Stat(configPath); err == nil {
			return configPath
		}
	}
	if exePath, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exePath), "config.yaml")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return configPath
}

func GetWeatherConfig() WeatherConfig {
	if config != nil {
		return config.Weather
	}
	return WeatherConfig{
		APIKey:  getEnv("OPENWEATHER_API_KEY", ""),
		City:    getEnv("WEATHER_CITY", "Bogor"),
		Country: getEnv("WEATHER_COUNTRY", "ID"),
	}
}

func GetIslamicAPIConfig() IslamicAPIConfig {
	var cfg IslamicAPIConfig
	if config != nil {
		cfg = config.IslamicAPI
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = getEnv("AHMADSANUSI_BASE_URL", "https://api.ahmadsanusi.com")
	}
	if envKey := os.Getenv("AHMADSANUSI_API_KEY"); envKey != "" {
		cfg.APIKey = envKey
	}
	if cfg.SholatKode == "" {
		cfg.SholatKode = getEnv("AHMADSANUSI_SHOLAT_KODE", "32.01")
	}
	if cfg.CacheTTLMinutes <= 0 {
		cfg.CacheTTLMinutes = 360 // 6 hours default
	}
	return cfg
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
