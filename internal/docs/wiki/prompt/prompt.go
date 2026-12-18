// Package prompt loads and renders wiki AI prompt templates.
package prompt

import (
	"bytes"
	"embed"
	"fmt"
	"strings"
	"text/template"
)

//go:embed prompts/*.txt prompts/_shared/*.txt
var promptFS embed.FS

// Render executes the named prompt template with data. All shared fragments
// are parsed into the same set, so a prompt file may reference them via
// {{template "name" .}}. The public API is unchanged.
func Render(name string, data any) (string, error) {
	shared, err := promptFS.ReadDir("prompts/_shared")
	if err != nil {
		return "", fmt.Errorf("read shared prompts: %w", err)
	}
	patterns := []string{"prompts/" + name}
	for _, entry := range shared {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".txt") {
			patterns = append(patterns, "prompts/_shared/"+entry.Name())
		}
	}
	tmpl, err := template.New(name).
		Option("missingkey=error").
		ParseFS(promptFS, patterns...)
	if err != nil {
		return "", fmt.Errorf("parse prompt %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("execute prompt %s: %w", name, err)
	}
	return buf.String(), nil
}
