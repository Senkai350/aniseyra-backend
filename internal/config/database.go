package config

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// DatabaseDSN returns the explicit connection string, if provided, or builds
// one from POSTGRES_* variables. Never log the returned value: it contains
// credentials. The password is a literal value and is escaped by net/url.
func DatabaseDSN() (string, error) {
	if dsn := strings.TrimSpace(os.Getenv("DATABASE_URL")); dsn != "" {
		return dsn, nil
	}

	host := value("POSTGRES_HOST", "127.0.0.1")
	port := value("POSTGRES_PORT", "5432")
	database := value("POSTGRES_DB", "aniseyra")
	user := value("POSTGRES_USER", "aniseyra")
	password := os.Getenv("POSTGRES_PASSWORD")
	sslmode := value("POSTGRES_SSLMODE", "disable")

	if password == "" {
		return "", errors.New("POSTGRES_PASSWORD is required when DATABASE_URL is not set")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" || strings.ContainsAny(host, " /,?#@[]\t\r\n") || (strings.Contains(host, ":") && net.ParseIP(host) == nil) {
		return "", errors.New("POSTGRES_HOST must be a hostname or IP address without a port")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", errors.New("POSTGRES_PORT must be between 1 and 65535")
	}
	switch sslmode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return "", errors.New("invalid POSTGRES_SSLMODE")
	}
	if strings.ContainsRune(database, 0) || strings.ContainsRune(user, 0) || strings.ContainsRune(password, 0) {
		return "", errors.New("PostgreSQL credentials must not contain NUL")
	}

	// Put dbname in the query so names containing slashes or other reserved
	// characters also round-trip without path interpretation.
	params := url.Values{"dbname": {database}, "sslmode": {sslmode}}
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, strconv.Itoa(n)),
		RawQuery: params.Encode(),
	}
	return dsn.String(), nil
}

func value(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
