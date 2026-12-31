//go:build cgo

package controller

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_go "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tree_sitter_javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tree_sitter_rust "github.com/tree-sitter/tree-sitter-rust/bindings/go"
	tree_sitter_typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

var (
	astraTSOnce  sync.Once
	astraTSLangs struct {
		goLang, jsLang, tsLang, tsxLang, pyLang, rustLang *tree_sitter.Language
	}
)

func astraRepoMapLanguages() (goLang, jsLang, tsLang, tsxLang, pyLang, rustLang *tree_sitter.Language) {
	astraTSOnce.Do(func() {
		astraTSLangs.goLang = tree_sitter.NewLanguage(tree_sitter_go.Language())
		astraTSLangs.jsLang = tree_sitter.NewLanguage(tree_sitter_javascript.Language())
		astraTSLangs.tsLang = tree_sitter.NewLanguage(tree_sitter_typescript.LanguageTypescript())
		astraTSLangs.tsxLang = tree_sitter.NewLanguage(tree_sitter_typescript.LanguageTSX())
		astraTSLangs.pyLang = tree_sitter.NewLanguage(tree_sitter_python.Language())
		astraTSLangs.rustLang = tree_sitter.NewLanguage(tree_sitter_rust.Language())
	})
	return astraTSLangs.goLang, astraTSLangs.jsLang, astraTSLangs.tsLang, astraTSLangs.tsxLang, astraTSLangs.pyLang, astraTSLangs.rustLang
}

func astraRepoMapLanguageForFile(filename string) (lang *tree_sitter.Language, family string) {
	goLang, jsLang, tsLang, tsxLang, pyLang, rustLang := astraRepoMapLanguages()
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".go":
		return goLang, "go"
	case ".js", ".jsx":
		return jsLang, "js"
	case ".ts":
		return tsLang, "ts"
	case ".tsx":
		return tsxLang, "tsx"
	case ".py":
		return pyLang, "py"
	case ".rs":
		return rustLang, "rust"
	}
	return nil, ""
}

func astraRepoMapNodeText(node *tree_sitter.Node, src []byte) string {
	if node == nil {
		return ""
	}
	return strings.TrimSpace(node.Utf8Text(src))
}

func astraRepoMapNodeName(node *tree_sitter.Node, src []byte) string {
	if node == nil {
		return ""
	}
	return astraRepoMapNodeText(node.ChildByFieldName("name"), src)
}

func astraRepoMapIsIdentKind(kind string) bool {
	switch kind {
	case "identifier", "type_identifier", "field_identifier", "property_identifier", "shorthand_property_identifier", "shorthand_property_identifier_pattern", "namespace_identifier", "package_identifier":
		return true
	}
	return false
}

func astraRepoMapSymbolForNode(node *tree_sitter.Node, src []byte, family string) (astraRepoMapSymbol, bool) {
	line := int(node.StartPosition().Row) + 1
	kind := node.Kind()
	name := astraRepoMapNodeName(node, src)
	text := ""
	switch family {
	case "go":
		switch kind {
		case "function_declaration", "method_declaration":
			if name != "" {
				text = "func " + name
			}
		case "type_spec":
			if name != "" {
				text = "type " + name
			}
		}
	case "py":
		switch kind {
		case "function_definition":
			if name != "" {
				text = "def " + name
			}
		case "class_definition":
			if name != "" {
				text = "class " + name
			}
		}
	case "js", "ts", "tsx":
		switch kind {
		case "function_declaration", "generator_function_declaration", "method_definition":
			if name != "" {
				text = "function " + name
			}
		case "class_declaration", "abstract_class_declaration":
			if name != "" {
				text = "class " + name
			}
		case "variable_declarator":
			if name != "" {
				val := node.ChildByFieldName("value")
				if val != nil {
					switch val.Kind() {
					case "arrow_function", "function_expression", "function":
						text = "const " + name + "()"
					}
				}
			}
		case "interface_declaration":
			if name != "" {
				text = "interface " + name
			}
		case "type_alias_declaration":
			if name != "" {
				text = "type " + name
			}
		case "enum_declaration":
			if name != "" {
				text = "enum " + name
			}
		}
	case "rust":
		switch kind {
		case "function_item":
			if name != "" {
				text = "fn " + name
			}
		case "struct_item":
			if name != "" {
				text = "struct " + name
			}
		case "enum_item":
			if name != "" {
				text = "enum " + name
			}
		case "trait_item":
			if name != "" {
				text = "trait " + name
			}
		case "type_item":
			if name != "" {
				text = "type " + name
			}
		}
	}
	if text == "" {
		return astraRepoMapSymbol{}, false
	}
	return astraRepoMapSymbol{Line: line, Text: text}, true
}

// astraRepoMapASTExtract uses tree-sitter to extract declarations and
// identifier references. Comments and string literals are never parsed as
// symbols or refs. Returns ok=false for unsupported languages or parse
// failures so callers can fall back to regex extraction.
func astraRepoMapASTExtract(filename, content string) (symbols []astraRepoMapSymbol, refs []string, ok bool) {
	lang, family := astraRepoMapLanguageForFile(filename)
	if lang == nil {
		return nil, nil, false
	}
	src := []byte(content)
	parser := tree_sitter.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(lang); err != nil {
		return nil, nil, false
	}
	tree := parser.Parse(src, nil)
	if tree == nil {
		return nil, nil, false
	}
	defer tree.Close()
	root := tree.RootNode()
	if root == nil {
		return nil, nil, false
	}
	refSet := map[string]bool{}
	const maxRefs = 20000
	var walk func(n *tree_sitter.Node)
	walk = func(n *tree_sitter.Node) {
		if n == nil {
			return
		}
		if sym, yes := astraRepoMapSymbolForNode(n, src, family); yes {
			symbols = append(symbols, sym)
		}
		if astraRepoMapIsIdentKind(n.Kind()) && len(refSet) < maxRefs {
			if txt := astraRepoMapNodeText(n, src); txt != "" && len(txt) <= 256 {
				refSet[txt] = true
			}
		}
		count := n.NamedChildCount()
		for i := uint(0); i < count; i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(root)
	sort.SliceStable(symbols, func(i, j int) bool {
		if symbols[i].Line != symbols[j].Line {
			return symbols[i].Line < symbols[j].Line
		}
		return symbols[i].Text < symbols[j].Text
	})
	refs = make([]string, 0, len(refSet))
	for r := range refSet {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	return symbols, refs, true
}
