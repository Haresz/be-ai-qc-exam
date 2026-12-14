package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// LoadDotEnv loads a dotenv file without overriding variables that already
// exist in the process environment. A missing file is ignored. Parse errors
// never include file contents or values.
func LoadDotEnv(path string) error {
	//nolint:gosec // the caller chooses which dotenv file to load
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read %s", path)
	}

	raw = bytes.TrimPrefix(raw, utf8BOM)
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	raw = bytes.ReplaceAll(raw, []byte("\r"), []byte("\n"))

	values, err := godotenv.Unmarshal(string(raw))
	if err != nil {
		return fmt.Errorf("parse %s: invalid syntax", path)
	}
	for key, value := range values {
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set %s from %s", key, path)
		}
	}
	return nil
}
