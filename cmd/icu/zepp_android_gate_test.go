package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// androidLoginFuncs are the functions that perform the Android Zepp login
// (com.huami.midong). Production code may call them only from the allowlisted
// wrappers that sit behind --android-unsafe.
var androidLoginFuncs = map[string]bool{ //nolint:gochecknoglobals // fixed table of Android login symbols
	"ZeppLogin":           true,
	"ZeppLoginWithURLs":   true,
	"ZeppLoginSession":    true,
	"zeppLoginWithDevice": true,
	"zeppLogin":           true,
}

// allowedAndroidCallers lists production functions that may call an Android
// login function, and which callees they may call. Tests are ignored.
var allowedAndroidCallers = map[string]map[string]bool{ //nolint:gochecknoglobals // fixed table of gated callers
	"github.com/Thejuampi/icu.ZeppLogin": {
		"ZeppLoginWithURLs": true,
	},
	"github.com/Thejuampi/icu.ZeppLoginWithURLs": {
		"zeppLoginWithDevice": true,
	},
	"github.com/Thejuampi/icu.ZeppLoginSession": {
		"zeppLoginWithDevice": true,
	},
	"main.zeppLogin": {
		"ZeppLoginSession": true,
	},
	"main.authenticateZeppLogin": {
		"zeppLogin": true,
	},
}

func TestAndroidLoginOnlyReachableThroughUnsafeGate(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..")
	fset, info, files, err := typecheckProduction(root,
		scanPkg{path: "github.com/Thejuampi/icu", dir: root},
		scanPkg{path: "main", dir: filepath.Join(root, "cmd", "icu")},
	)
	if err != nil {
		t.Fatal(err)
	}

	var violations []string
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			caller := qualifiedFuncName(fn, info)
			for _, call := range androidLoginCalls(fn.Body, info) {
				if !allowedAndroidCallers[caller][call.name] {
					pos := fset.Position(call.pos)
					violations = append(violations, fmt.Sprintf(
						"%s: %s calls Android login %s (only --android-unsafe may reach it)",
						pos, caller, call.name,
					))
				}
			}

			return false
		})
	}

	if err := authenticateZeppLoginOnlyWhenAndroid(files, info, fset); err != nil {
		violations = append(violations, err.Error())
	}
	if err := authenticateCallersPassGate(files, info, fset); err != nil {
		violations = append(violations, err.Error())
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("Android login escaped the --android-unsafe gate:\n%s", strings.Join(violations, "\n"))
	}
}

type androidCall struct {
	name string
	pos  token.Pos
}

func androidLoginCalls(body *ast.BlockStmt, info *types.Info) []androidCall {
	var out []androidCall
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name, ok := calleeFuncName(call.Fun, info)
		if ok && androidLoginFuncs[name] {
			out = append(out, androidCall{name: name, pos: call.Pos()})
		}

		return true
	})

	return out
}

func calleeFuncName(fun ast.Expr, info *types.Info) (string, bool) {
	obj := funcObject(fun, info)
	fn, ok := obj.(*types.Func)
	if !ok || fn.Parent() == nil {
		return "", false
	}

	return fn.Name(), true
}

func funcObject(fun ast.Expr, info *types.Info) types.Object {
	switch v := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return info.Uses[v]
	case *ast.SelectorExpr:
		return info.Uses[v.Sel]
	default:
		return nil
	}
}

func qualifiedFuncName(fn *ast.FuncDecl, info *types.Info) string {
	obj, _ := info.Defs[fn.Name].(*types.Func)
	if obj == nil || obj.Pkg() == nil {
		return fn.Name.Name
	}
	if fn.Recv != nil {
		return obj.Pkg().Path() + "." + obj.Name()
	}

	return obj.Pkg().Path() + "." + obj.Name()
}

// authenticateZeppLoginOnlyWhenAndroid requires that the call to zeppLogin
// inside authenticateZeppLogin is under `if android` (the android parameter,
// not negated). That is the runtime gate behind --android-unsafe.
func authenticateZeppLoginOnlyWhenAndroid(files map[string]*ast.File, info *types.Info, fset *token.FileSet) error {
	var fn *ast.FuncDecl
	for _, file := range files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Name.Name != "authenticateZeppLogin" || fd.Recv != nil {
				continue
			}
			fn = fd
		}
	}
	if fn == nil || fn.Body == nil {
		return errors.New("authenticateZeppLogin is missing")
	}
	androidObj := paramObject(fn, "android", info)
	if androidObj == nil {
		return errors.New("authenticateZeppLogin is missing an android parameter")
	}

	var unguarded []string
	var found bool
	var visit func(ast.Node, bool)
	visit = func(n ast.Node, gated bool) {
		switch v := n.(type) {
		case *ast.IfStmt:
			positive := condIsObject(v.Cond, androidObj, info)
			negated := condIsNotObject(v.Cond, androidObj, info)
			if v.Body != nil {
				visit(v.Body, gated || positive)
			}
			if v.Else != nil {
				visit(v.Else, gated || negated)
			}
		case *ast.BlockStmt:
			for _, stmt := range v.List {
				visit(stmt, gated)
			}
		case *ast.CallExpr:
			name, ok := calleeFuncName(v.Fun, info)
			if ok && name == "zeppLogin" {
				found = true
				if !gated {
					unguarded = append(unguarded, fset.Position(v.Pos()).String())
				}
			}
			for _, arg := range v.Args {
				ast.Inspect(arg, func(inner ast.Node) bool {
					if call, isCall := inner.(*ast.CallExpr); isCall {
						visit(call, gated)
					}

					return true
				})
			}
		default:
			// Descend into for/switch/etc. without changing the gate.
			switch v := n.(type) {
			case *ast.ForStmt:
				if v.Body != nil {
					visit(v.Body, gated)
				}
			case *ast.RangeStmt:
				if v.Body != nil {
					visit(v.Body, gated)
				}
			case *ast.SwitchStmt:
				if v.Body != nil {
					visit(v.Body, gated)
				}
			case *ast.TypeSwitchStmt:
				if v.Body != nil {
					visit(v.Body, gated)
				}
			case *ast.SelectStmt:
				if v.Body != nil {
					visit(v.Body, gated)
				}
			case *ast.CaseClause:
				for _, stmt := range v.Body {
					visit(stmt, gated)
				}
			case *ast.CommClause:
				for _, stmt := range v.Body {
					visit(stmt, gated)
				}
			case *ast.AssignStmt:
				for _, rhs := range v.Rhs {
					ast.Inspect(rhs, func(inner ast.Node) bool {
						if call, isCall := inner.(*ast.CallExpr); isCall {
							visit(call, gated)
						}

						return true
					})
				}
			case *ast.ReturnStmt:
				for _, res := range v.Results {
					ast.Inspect(res, func(inner ast.Node) bool {
						if call, isCall := inner.(*ast.CallExpr); isCall {
							visit(call, gated)
						}

						return true
					})
				}
			case *ast.ExprStmt:
				visit(v.X, gated)
			case *ast.DeferStmt:
				visit(v.Call, gated)
			case *ast.GoStmt:
				visit(v.Call, gated)
			}
		}
	}
	visit(fn.Body, false)
	if !found {
		return errors.New("authenticateZeppLogin does not call zeppLogin")
	}
	if len(unguarded) > 0 {
		return fmt.Errorf("authenticateZeppLogin calls zeppLogin outside if android: %s", strings.Join(unguarded, ", "))
	}

	return nil
}

func paramObject(fn *ast.FuncDecl, name string, info *types.Info) types.Object {
	if fn.Type == nil || fn.Type.Params == nil {
		return nil
	}
	for _, field := range fn.Type.Params.List {
		for _, ident := range field.Names {
			if ident.Name == name {
				return info.Defs[ident]
			}
		}
	}

	return nil
}

func condIsObject(cond ast.Expr, obj types.Object, info *types.Info) bool {
	id, ok := ast.Unparen(cond).(*ast.Ident)

	return ok && (info.Uses[id] == obj || info.Defs[id] == obj)
}

func condIsNotObject(cond ast.Expr, obj types.Object, info *types.Info) bool {
	unary, ok := ast.Unparen(cond).(*ast.UnaryExpr)
	if !ok || unary.Op != token.NOT {
		return false
	}

	return condIsObject(unary.X, obj, info)
}

// authenticateCallersPassGate requires that production callers of
// authenticateZeppLogin are only runZeppLogin and runZeppToken, and that
// the android argument comes from zeppUsesAndroidLogin (the --android-unsafe
// flag reader) in those production paths.
func authenticateCallersPassGate(files map[string]*ast.File, info *types.Info, fset *token.FileSet) error {
	allowed := map[string]bool{
		"main.runZeppLogin": true,
		"main.runZeppToken": true,
	}
	var violations []string
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			caller := qualifiedFuncName(fn, info)
			ast.Inspect(fn.Body, func(inner ast.Node) bool {
				call, isCall := inner.(*ast.CallExpr)
				if !isCall {
					return true
				}
				name, ok := calleeFuncName(call.Fun, info)
				if !ok || name != "authenticateZeppLogin" {
					return true
				}
				if !allowed[caller] {
					violations = append(violations, fmt.Sprintf(
						"%s: %s calls authenticateZeppLogin; only runZeppLogin and runZeppToken may",
						fset.Position(call.Pos()), caller,
					))

					return false
				}
				if caller == "main.runZeppLogin" && !funcCalls(fn, "zeppUsesAndroidLogin", info) {
					violations = append(violations, "runZeppLogin must call zeppUsesAndroidLogin before authenticateZeppLogin")
				}

				return true
			})

			return false
		})
	}

	// zeppTokenCommand is the only production path into runZeppToken and
	// must obtain android from zeppUsesAndroidLogin.
	var tokenCmd *ast.FuncDecl
	for _, file := range files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if ok && fd.Name.Name == "zeppTokenCommand" && fd.Recv == nil {
				tokenCmd = fd
			}
		}
	}
	if tokenCmd == nil || tokenCmd.Body == nil {
		violations = append(violations, "zeppTokenCommand is missing")
	} else if !funcCalls(tokenCmd, "zeppUsesAndroidLogin", info) || !funcCalls(tokenCmd, "runZeppToken", info) {
		violations = append(violations, "zeppTokenCommand must call zeppUsesAndroidLogin and runZeppToken")
	}

	if len(violations) > 0 {
		return fmt.Errorf("%s", strings.Join(violations, "\n"))
	}

	return nil
}

func funcCalls(fn *ast.FuncDecl, name string, info *types.Info) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		got, ok := calleeFuncName(call.Fun, info)
		if ok && got == name {
			found = true
		}

		return true
	})

	return found
}

type scanPkg struct{ path, dir string }

func typecheckProduction(root string, pkgs ...scanPkg) (*token.FileSet, *types.Info, map[string]*ast.File, error) {
	_ = root
	fset := token.NewFileSet()
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	checked := map[string]*types.Package{}
	imp := &prodImporter{std: importer.ForCompiler(fset, "source", nil), pkgs: checked}
	files := map[string]*ast.File{}

	for _, p := range pkgs {
		bp, err := build.ImportDir(p.dir, 0)
		if err != nil {
			return nil, nil, nil, err
		}
		parsed := make([]*ast.File, 0, len(bp.GoFiles))
		for _, name := range bp.GoFiles {
			path := filepath.Join(p.dir, name)
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return nil, nil, nil, err
			}
			parsed = append(parsed, file)
			files[path] = file
		}
		var typeErrs []string
		conf := types.Config{Importer: imp, Error: func(err error) {
			if !strings.Contains(err.Error(), "term.") {
				typeErrs = append(typeErrs, err.Error())
			}
		}}
		pkg, _ := conf.Check(p.path, fset, parsed, info)
		if len(typeErrs) > 0 {
			return nil, nil, nil, fmt.Errorf("type-check %s: %s", p.path, strings.Join(typeErrs, "; "))
		}
		checked[p.path] = pkg
	}

	return fset, info, files, nil
}

type prodImporter struct {
	std  types.Importer
	pkgs map[string]*types.Package
}

func (imp *prodImporter) Import(path string) (*types.Package, error) {
	if pkg, ok := imp.pkgs[path]; ok {
		return pkg, nil
	}
	if !strings.Contains(strings.Split(path, "/")[0], ".") {
		return imp.std.Import(path)
	}
	pkg := types.NewPackage(path, path[strings.LastIndex(path, "/")+1:])
	pkg.MarkComplete()
	imp.pkgs[path] = pkg

	return pkg, nil
}
