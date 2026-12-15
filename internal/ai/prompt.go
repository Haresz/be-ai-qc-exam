package ai

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"

	"github.com/ai-qc-exam/backend/internal/domain"
)

//go:embed prompts/*.tmpl
var promptFS embed.FS

//go:embed schemas/*.json
var schemaFS embed.FS

type promptSchema struct {
	schema map[string]any
	raw    string
}

type promptData struct {
	Schema     string
	Hints      string
	Config     string
	Strictness string
	Notes      string
	Questions  string
}

func loadSchemas() (map[string]promptSchema, error) {
	names := []string{"extract_key", "extract_submission", "grade_essay"}
	schemas := make(map[string]promptSchema, len(names))
	for _, name := range names {
		raw, err := schemaFS.ReadFile("schemas/" + name + ".json")
		if err != nil {
			return nil, fmt.Errorf("read schema %s: %w", name, err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			return nil, fmt.Errorf("parse schema %s: %w", name, err)
		}
		schemas[name] = promptSchema{schema: schema, raw: string(raw)}
	}
	return schemas, nil
}

func renderPrompt(name string, schema promptSchema, data promptData) (string, error) {
	raw, err := promptFS.ReadFile("prompts/" + name + ".tmpl")
	if err != nil {
		return "", fmt.Errorf("read prompt %s: %w", name, err)
	}
	tmpl, err := template.New(name).Option("missingkey=error").Parse(string(raw))
	if err != nil {
		return "", fmt.Errorf("parse prompt %s: %w", name, err)
	}
	data.Schema = schema.raw

	var rendered strings.Builder
	if err := tmpl.Execute(&rendered, data); err != nil {
		return "", fmt.Errorf("render prompt %s: %w", name, err)
	}
	return rendered.String(), nil
}

func quoteJSON(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal prompt data: %w", err)
	}
	return string(raw), nil
}

func strictnessInstruction(strictness domain.EssayStrictness) string {
	switch strictness {
	case domain.StrictnessStrict:
		return "Strict: award full credit only when the student answer clearly includes the expected meaning and all important supporting points. Penalize missing or vague reasoning."
	case domain.StrictnessLenient:
		return "Lenient: award credit when the student communicates the core expected meaning, even if wording is simple or some supporting detail is missing."
	default:
		return "Medium: award credit for the expected meaning and the main supporting points. Minor wording differences should not reduce credit."
	}
}
