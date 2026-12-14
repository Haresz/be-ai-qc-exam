// Command env-check reports which environment variables are set, unset, or
// invalid without printing any values.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/ai-qc-exam/backend/internal/config"
)

var assignment = regexp.MustCompile(`^\s*#?\s*([A-Z][A-Z0-9_]*)\s*=`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	examplePath := flag.String("example", ".env.example", "dotenv example file")
	flag.Parse()

	if err := config.LoadDotEnv(".env"); err != nil {
		return err
	}

	names, err := exampleNames(*examplePath)
	if err != nil {
		return err
	}

	reports, checkErr := config.CheckEnv(os.LookupEnv, config.CurrentPhase, names)
	for _, report := range reports {
		fmt.Printf("%s: %s\n", report.Name, report.Status)
	}
	if checkErr != nil {
		return checkErr
	}

	var invalid []string
	for _, report := range reports {
		if report.Status == config.EnvInvalid {
			invalid = append(invalid, report.Name)
		}
	}
	if len(invalid) > 0 {
		return fmt.Errorf("invalid environment variables: %s", strings.Join(invalid, ", "))
	}
	return nil
}

func exampleNames(path string) ([]string, error) {
	//nolint:gosec // path comes from the -example flag
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s", path)
	}
	defer func() { _ = file.Close() }()

	seen := make(map[string]bool)
	var names []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		match := assignment.FindStringSubmatch(scanner.Text())
		if match == nil {
			continue
		}
		name := match[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read %s", path)
	}
	return names, nil
}
