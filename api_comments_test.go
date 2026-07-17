package nano_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func TestExportedAPIsHaveChineseComments(t *testing.T) {
	t.Helper()
	fset := token.NewFileSet()
	missing := make([]string, 0)
	err := filepath.Walk(".", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			if path != "." && (strings.HasPrefix(info.Name(), ".") || info.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if isGeneratedGoFile(file) {
			return nil
		}
		for _, decl := range file.Decls {
			switch current := decl.(type) {
			case *ast.FuncDecl:
				if current.Name.IsExported() && !hasChineseComment(current.Doc) {
					missing = append(missing, apiCommentFailure(fset, path, current.Pos(), current.Name.Name))
				}
			case *ast.GenDecl:
				collectGenDeclCommentFailures(fset, path, current, &missing)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) == 0 {
		return
	}
	sort.Strings(missing)
	t.Fatalf("以下导出 API 缺少中文职责注释：\n%s", strings.Join(missing, "\n"))
}

func collectGenDeclCommentFailures(fset *token.FileSet, path string, decl *ast.GenDecl, missing *[]string) {
	for _, rawSpec := range decl.Specs {
		switch spec := rawSpec.(type) {
		case *ast.TypeSpec:
			if spec.Name.IsExported() && !hasChineseComment(firstComment(spec.Doc, decl.Doc)) {
				*missing = append(*missing, apiCommentFailure(fset, path, spec.Pos(), spec.Name.Name))
			}
		case *ast.ValueSpec:
			for _, name := range spec.Names {
				if name.IsExported() && !hasChineseComment(firstComment(spec.Doc, decl.Doc)) {
					*missing = append(*missing, apiCommentFailure(fset, path, name.Pos(), name.Name))
				}
			}
		}
	}
}

func firstComment(primary, fallback *ast.CommentGroup) *ast.CommentGroup {
	if primary != nil {
		return primary
	}
	return fallback
}

func hasChineseComment(group *ast.CommentGroup) bool {
	if group == nil {
		return false
	}
	for _, character := range group.Text() {
		if unicode.Is(unicode.Han, character) {
			return true
		}
	}
	return false
}

func isGeneratedGoFile(file *ast.File) bool {
	for _, group := range file.Comments {
		if strings.Contains(group.Text(), "Code generated") {
			return true
		}
	}
	return false
}

func apiCommentFailure(fset *token.FileSet, path string, position token.Pos, name string) string {
	return path + ":" + strconv.Itoa(fset.Position(position).Line) + " " + name
}
