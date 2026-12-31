// Package tools holds the sources of the ready-made job images, so any machine
// can build them for itself, with the models inside.
package tools

import "embed"

//go:embed Dockerfile embed.py tools.py
var Jobs embed.FS

//go:embed gpu/Dockerfile gpu/gpu.py
var GPU embed.FS

//go:embed extra/Dockerfile extra/more.py
var Extra embed.FS

//go:embed haystack/Dockerfile haystack/index.py
var Haystack embed.FS

//go:embed data/Dockerfile data/sql.py
var Data embed.FS

//go:embed notebook/Dockerfile
var Notebook embed.FS
