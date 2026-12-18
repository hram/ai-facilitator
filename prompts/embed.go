package prompts

import (
	"embed"
	"fmt"
)

//go:embed *.txt
var files embed.FS

func Read(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(fmt.Sprintf("prompt %s: %v", name, err))
	}
	return string(b)
}
