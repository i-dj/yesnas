// check finds text that breaks the translation rules: go run ./internal/i18n/check ./internal ./cmd
//
// Two kinds of problems are listed:
//   - Chinese outside the zh_*.go translation files (comments included; test files are skipped);
//   - English messages shown to users (errors, event records, HTTP failures) that have no Chinese.
//
// A line marked i18n:skip is not checked for missing Chinese (for example text matched against command output).
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"yesnas/internal/i18n"
)

func main() {
	han, missing := 0, 0
	for _, root := range os.Args[1:] {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			if strings.HasPrefix(filepath.Base(path), "zh_") {
				return nil
			}
			h, m := file(path)
			han += h
			missing += m
			return nil
		})
	}
	if han+missing > 0 {
		fmt.Printf("%d lines with Chinese outside zh files, %d messages without Chinese\n", han, missing)
		os.Exit(1)
	}
}

// shown are calls whose string arguments reach users
var shown = map[string]bool{"errors.New": true, "fmt.Errorf": true, "httpx.Fail": true, "Record": true}

func file(path string) (han, missing int) {
	src, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	lines := strings.Split(string(src), "\n")
	for i, l := range lines {
		if i18n.HasHan(l) {
			fmt.Printf("%s:%d: Chinese: %s\n", path, i+1, strings.TrimSpace(l))
			han++
		}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		panic(err)
	}
	ast.Inspect(f, func(node ast.Node) bool {
		c, ok := node.(*ast.CallExpr)
		if !ok || !shown[name(c.Fun)] {
			return true
		}
		for _, a := range c.Args {
			lit, ok := a.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			s, err := strconv.Unquote(lit.Value)
			pos := fset.Position(lit.Pos())
			// internal errors start in lower case and are wrapped into a message that is translated
			if err != nil || !strings.Contains(s, " ") || !upper(s) || i18n.Done(s) || strings.Contains(lines[pos.Line-1], "i18n:skip") {
				continue
			}
			fmt.Printf("%s:%d: no Chinese: %s\n", path, pos.Line, s)
			missing++
		}
		return true
	})
	return han, missing
}

// name is the called function: "errors.New", or the method name alone, like "Record"
func name(e ast.Expr) string {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "errors" || id.Name == "fmt" || id.Name == "httpx") {
		return id.Name + "." + sel.Sel.Name
	}
	return sel.Sel.Name
}

func upper(s string) bool { return s != "" && s[0] >= 'A' && s[0] <= 'Z' }
