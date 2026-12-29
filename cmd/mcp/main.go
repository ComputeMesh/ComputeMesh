// Command mcp lets an AI assistant use ComputeMesh over the Model Context Protocol (stdio).
package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"computemesh/internal/mcp"
)

// setting reads the environment, then the local ~/.computemesh/env file,
// so the key need not be copied into the assistant's configuration.
func setting(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	data, _ := os.ReadFile(filepath.Join(home, ".computemesh", "env"))
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "export "+name+"="); ok {
			return v
		}
	}
	return fallback
}

func main() {
	key := setting("MESH_API_KEY", "")
	if key == "" {
		log.Fatal("set MESH_API_KEY")
	}
	if err := mcp.Stdio(setting("MESH_SERVER", "http://127.0.0.1:8080"), key, os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
