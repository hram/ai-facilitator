package skills

import (
	"embed"
	"io/fs"
	"sort"
	"strings"
)

//go:embed *.md
var files embed.FS

func Catalog() string {
	entries, err := fs.Glob(files, "*.md")
	if err != nil {
		panic(err)
	}
	sort.Strings(entries)
	var b strings.Builder
	b.WriteString("# Методики фасилитации\n\n")
	b.WriteString("Выбери одну основную методику под текущую ситуацию. Не перечисляй весь каталог в ответе.\n")
	for _, name := range entries {
		raw, err := files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		b.WriteString("\n")
		b.Write(raw)
		b.WriteString("\n")
	}
	return b.String()
}
