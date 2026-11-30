package icu

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// wrapAllowlist is the set of root zepp_*.go fmt.Errorf sites that take an
// error argument without %w, each with a reason. Keep it empty unless a
// site truly must not wrap.
var wrapAllowlist = map[string]string{ //nolint:gochecknoglobals // fixed allowlist of fmt.Errorf sites
	// none: every error argument in root zepp_*.go must be wrapped with %w
	// so errors.Is/As keep working (#60 M1).
}

func TestZeppErrorfWrapsErrorArguments(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	all, zeppFiles, err := parseIcuAndZeppFiles(fset)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if _, err := conf.Check("github.com/Thejuampi/icu", fset, all, info); err != nil {
		t.Fatalf("type-check: %v", err)
	}

	errorIface, ok := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	if !ok {
		t.Fatal("error interface")
	}

	var failures []string
	for _, file := range zeppFiles {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isFmtErrorf(call, info) || len(call.Args) < 1 {
				return true
			}
			format, ok := constString(call.Args[0], info)
			if !ok {
				pos := fset.Position(call.Pos())
				failures = append(failures, pos.String()+": fmt.Errorf format is not a constant")

				return true
			}
			errorArgs := 0
			for _, arg := range call.Args[1:] {
				if typ := info.TypeOf(arg); typ != nil && types.Implements(typ, errorIface) {
					errorArgs++
				}
			}
			if errorArgs == 0 {
				return true
			}
			wraps := strings.Count(format, "%w")
			if wraps >= errorArgs {
				return true
			}
			pos := fset.Position(call.Pos())
			key := fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)
			if reason, allowed := wrapAllowlist[key]; allowed {
				t.Logf("allowlisted %s: %s", key, reason)

				return true
			}
			failures = append(failures, fmt.Sprintf(
				"%s: fmt.Errorf has %d error argument(s) but format %q contains %d %%w (every error must be wrapped)",
				pos, errorArgs, format, wraps,
			))

			return true
		})
	}

	if len(failures) > 0 {
		sort.Strings(failures)
		t.Fatalf("zepp_*.go fmt.Errorf must wrap error arguments with %%w:\n%s", strings.Join(failures, "\n"))
	}
}

func parseIcuAndZeppFiles(fset *token.FileSet) ([]*ast.File, []*ast.File, error) {
	entries, err := os.ReadDir(".")
	if err != nil {
		return nil, nil, err
	}
	var all, zeppFiles []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		all = append(all, file)
		if strings.HasPrefix(name, "zepp_") {
			zeppFiles = append(zeppFiles, file)
		}
	}
	if len(zeppFiles) == 0 {
		return nil, nil, errors.New("no root zepp_*.go files found")
	}

	return all, zeppFiles, nil
}

func isFmtErrorf(call *ast.CallExpr, info *types.Info) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Errorf" {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	pkg, ok := info.Uses[id].(*types.PkgName)

	return ok && pkg.Imported() != nil && pkg.Imported().Path() == "fmt"
}

func constString(expr ast.Expr, info *types.Info) (string, bool) {
	tv, ok := info.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(tv.Value), true
}
