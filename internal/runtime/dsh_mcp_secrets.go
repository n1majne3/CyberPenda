package runtime

import (
	"encoding/json"
	"os"
	"strings"
)

func DSHMCPSecretValues(path string) []string {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		Servers []struct {
			Env []struct {
				Value string `json:"value"`
			} `json:"env"`
			Headers []struct {
				Value string `json:"value"`
			} `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	var values []string
	for _, server := range doc.Servers {
		for _, entry := range server.Env {
			if value := strings.TrimSpace(entry.Value); value != "" {
				values = append(values, value)
			}
		}
		for _, entry := range server.Headers {
			if value := strings.TrimSpace(entry.Value); value != "" {
				values = append(values, value)
			}
		}
	}
	return values
}
