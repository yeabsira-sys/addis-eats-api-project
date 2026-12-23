package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type smtpConfig struct {
	host   string
	port   int
	user   string
	pass   string
	sender string
}

type aiConfig struct {
	enabled     bool
	apiKey      string
	model       string
	dailyCapUSD float64
}

// config is the single source of runtime configuration. Every value that differs
// between machines is loaded here (or defaulted here); nothing is read from the
// environment anywhere else in the program.
type config struct {
	addr           string
	port           int
	env            string
	jwtSecret      string
	origins        []string
	uploadDir      string
	maxUploadBytes int64
	workers        int
	queueSize      int
	smtp           smtpConfig
	ai             aiConfig
}

// loadConfig reads environment variables and validates required values. It fails
// loudly, naming the missing variable, instead of starting with an insecure default.
func loadConfig() (config, error) {
	port, err := envInt("PORT", 8080)
	if err != nil {
		return config{}, err
	}
	maxUpload, err := envInt64("MAX_UPLOAD_BYTES", 5_242_880)
	if err != nil {
		return config{}, err
	}
	workers, err := envInt("WORKERS", 8)
	if err != nil {
		return config{}, err
	}
	queueSize, err := envInt("QUEUE_SIZE", 100)
	if err != nil {
		return config{}, err
	}
	smtpPort, err := envInt("SMTP_PORT", 1025)
	if err != nil {
		return config{}, err
	}
	aiCap, err := envFloat("AI_DAILY_CAP_USD", 5)
	if err != nil {
		return config{}, err
	}
	aiEnabled, err := envBool("AI_ENABLED", false)
	if err != nil {
		return config{}, err
	}

	jwtSecret := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if jwtSecret == "" {
		return config{}, errors.New("JWT_SECRET is required and has no default")
	}
	if len(jwtSecret) < 16 {
		return config{}, errors.New("JWT_SECRET must be at least 16 characters")
	}
	if aiEnabled && strings.TrimSpace(os.Getenv("AI_API_KEY")) == "" {
		return config{}, errors.New("AI_API_KEY is required when AI_ENABLED=true")
	}
	if port < 1 || port > 65535 {
		return config{}, errors.New("PORT must be between 1 and 65535")
	}
	if maxUpload < 1 {
		return config{}, errors.New("MAX_UPLOAD_BYTES must be positive")
	}
	if workers < 1 {
		return config{}, errors.New("WORKERS must be at least 1")
	}
	if queueSize < 1 {
		return config{}, errors.New("QUEUE_SIZE must be at least 1")
	}

	rawOrigins := envString("ALLOWED_ORIGINS", "http://localhost:3000")
	origins := make([]string, 0)
	for _, o := range strings.Split(rawOrigins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	if len(origins) == 0 {
		return config{}, errors.New("ALLOWED_ORIGINS must contain at least one origin")
	}

	return config{
		addr:           fmt.Sprintf(":%d", port),
		port:           port,
		env:            envString("ENV", "development"),
		jwtSecret:      jwtSecret,
		origins:        origins,
		uploadDir:      envString("UPLOAD_DIR", "./uploads"),
		maxUploadBytes: maxUpload,
		workers:        workers,
		queueSize:      queueSize,
		smtp: smtpConfig{
			host:   envString("SMTP_HOST", "localhost"),
			port:   smtpPort,
			user:   os.Getenv("SMTP_USER"),
			pass:   os.Getenv("SMTP_PASS"),
			sender: envString("SMTP_SENDER", "no-reply@addiseats.et"),
		},
		ai: aiConfig{
			enabled:     aiEnabled,
			apiKey:      os.Getenv("AI_API_KEY"),
			model:       envString("AI_MODEL", "gpt-4o-mini"),
			dailyCapUSD: aiCap,
		},
	}, nil
}

func envString(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return i, nil
}

func envInt64(key string, def int64) (int64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	i, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return i, nil
}

func envFloat(key string, def float64) (float64, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%s must be a non-negative number", key)
	}
	return f, nil
}

func envBool(key string, def bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}
