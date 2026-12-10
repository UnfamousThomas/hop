package config

import (
	"embed"
	"strings"
)

//go:embed starter/*.yaml
var starterFS embed.FS

func Starter(plugins []string) string {
	var b strings.Builder
	read := func(name string) {
		data, err := starterFS.ReadFile("starter/" + name + ".yaml")
		if err == nil {
			b.Write(data)
		}
	}
	read("base")
	for _, p := range plugins {
		if p != "base" {
			read(p)
		}
	}
	return b.String()
}
