package tools

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
)

const maxOutlineSymbols = 300

type OutlineSymbol struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Signature string `json:"signature,omitempty"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine,omitempty"`
}

func (m *Manager) outlineFile(scope, path string) (Result, error) {
	v, err := m.workspace.Read(path)
	if err != nil {
		return Result{}, err
	}
	lines := strings.Split(v.Content, "\n")
	lang := outlineLanguage(v.Path)
	symbols, truncated, parseNote := extractOutline(lang, v.Content, lines)
	m.serve(scope, v.Path, v.Hash)
	out := map[string]any{
		"path":       v.Path,
		"hash":       v.Hash,
		"language":   lang,
		"totalLines": len(lines),
		"size":       v.Size,
		"symbols":    symbols,
		"truncated":  truncated,
	}
	if parseNote != "" {
		out["parseNote"] = parseNote
	}
	return encode(out), nil
}

func outlineLanguage(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts", ".tsx", ".mts", ".cts":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".rs":
		return "rust"
	case ".md", ".markdown":
		return "markdown"
	default:
		return "generic"
	}
}

func extractOutline(lang, content string, lines []string) ([]OutlineSymbol, bool, string) {
	if lang == "go" {
		syms, truncated, note := extractGoOutline(content)
		if note == "" || len(syms) > 0 {
			return syms, truncated, note
		}
	}
	return extractRegexOutline(lang, lines)
}

func extractGoOutline(content string) ([]OutlineSymbol, bool, string) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "file.go", content, parser.SkipObjectResolution)
	if file == nil {
		note := ""
		if err != nil {
			note = clip(err.Error(), 240)
		}
		return []OutlineSymbol{}, false, note
	}
	var symbols []OutlineSymbol
	truncated := false
	add := func(sym OutlineSymbol) bool {
		if len(symbols) >= maxOutlineSymbols {
			truncated = true
			return false
		}
		symbols = append(symbols, sym)
		return true
	}
	if file.Name != nil {
		add(OutlineSymbol{
			Name:      file.Name.Name,
			Kind:      "package",
			StartLine: fset.Position(file.Package).Line,
			EndLine:   fset.Position(file.Name.End()).Line,
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			start := fset.Position(d.Pos()).Line
			end := fset.Position(d.End()).Line
			kind := "function"
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = "method"
				recv := exprString(d.Recv.List[0].Type)
				if recv != "" {
					name = "(" + recv + ")." + name
				}
			}
			if !add(OutlineSymbol{Name: name, Kind: kind, Signature: clip("func "+name, 160), StartLine: start, EndLine: end}) {
				return symbols, true, ""
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					kind := "type"
					switch s.Type.(type) {
					case *ast.StructType:
						kind = "struct"
					case *ast.InterfaceType:
						kind = "interface"
					}
					if !add(OutlineSymbol{Name: s.Name.Name, Kind: kind, StartLine: fset.Position(s.Pos()).Line, EndLine: fset.Position(s.End()).Line}) {
						return symbols, true, ""
					}
				case *ast.ValueSpec:
					kind := strings.ToLower(d.Tok.String())
					for _, ident := range s.Names {
						if !add(OutlineSymbol{Name: ident.Name, Kind: kind, StartLine: fset.Position(ident.Pos()).Line, EndLine: fset.Position(s.End()).Line}) {
							return symbols, true, ""
						}
					}
				}
			}
		}
	}
	note := ""
	if err != nil {
		note = clip(err.Error(), 240)
	}
	return symbols, truncated, note
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + exprString(x.X)
	case *ast.IndexExpr:
		return exprString(x.X) + "[...]"
	case *ast.IndexListExpr:
		return exprString(x.X) + "[...]"
	}
	return ""
}

var (
	rePyClass      = regexp.MustCompile(`^([ \t]*)class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyFunc       = regexp.MustCompile(`^([ \t]*)(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reJSDecl       = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(function|class|interface|type|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reJSArrow      = regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][A-Za-z0-9_$]*)\s*=>`)
	reRustItem     = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(fn|struct|enum|trait|impl|mod)\s+([A-Za-z_][A-Za-z0-9_<>,\s:]*)`)
	reMarkdownHead = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	reGenericDef   = regexp.MustCompile(`^\s*(?:func|def|class|struct|interface|enum|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)
)

func extractRegexOutline(lang string, lines []string) ([]OutlineSymbol, bool, string) {
	symbols := make([]OutlineSymbol, 0, 32)
	truncated := false
	add := func(sym OutlineSymbol) bool {
		if len(symbols) >= maxOutlineSymbols {
			truncated = true
			return false
		}
		symbols = append(symbols, sym)
		return true
	}
	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		sig := clip(trimmed, 160)
		switch lang {
		case "python":
			if m := rePyClass.FindStringSubmatch(raw); len(m) == 3 {
				if !add(OutlineSymbol{Name: m[2], Kind: "class", Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			} else if m := rePyFunc.FindStringSubmatch(raw); len(m) == 3 {
				kind := "function"
				if len(m[1]) > 0 {
					kind = "method"
				}
				if !add(OutlineSymbol{Name: m[2], Kind: kind, Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			}
		case "typescript", "javascript":
			if m := reJSDecl.FindStringSubmatch(raw); len(m) == 3 {
				if !add(OutlineSymbol{Name: m[2], Kind: m[1], Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			} else if m := reJSArrow.FindStringSubmatch(raw); len(m) == 2 {
				if !add(OutlineSymbol{Name: m[1], Kind: "function", Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			}
		case "rust":
			if m := reRustItem.FindStringSubmatch(raw); len(m) == 3 {
				name := strings.TrimSpace(strings.TrimSuffix(m[2], "{"))
				if idx := strings.IndexAny(name, "({"); idx > 0 {
					name = strings.TrimSpace(name[:idx])
				}
				kind := m[1]
				if kind == "fn" {
					kind = "function"
				}
				if !add(OutlineSymbol{Name: name, Kind: kind, Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			}
		case "markdown":
			if m := reMarkdownHead.FindStringSubmatch(raw); len(m) == 3 {
				if !add(OutlineSymbol{Name: m[2], Kind: fmt.Sprintf("h%d", len(m[1])), Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			}
		default:
			if m := reGenericDef.FindStringSubmatch(raw); len(m) == 2 {
				if !add(OutlineSymbol{Name: m[1], Kind: "symbol", Signature: sig, StartLine: lineNo}) {
					return symbols, true, ""
				}
			}
		}
	}
	return symbols, truncated, ""
}
