// Command backend-domain-predicate-gate requires complex decisions to be
// composed from boolean methods on the owning domain types.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxRawTerms = 3

func main() {
	project := flag.String("project", "", "backend directory to inspect")
	flag.Parse()
	if strings.TrimSpace(*project) == "" {
		fmt.Fprintln(os.Stderr, "usage: go run backend-domain-predicate-gate/main.go --project <project>/backend")
		os.Exit(2)
	}
	findings, err := inspect(*project)
	if err != nil {
		fmt.Fprintln(os.Stderr, "backend domain predicate gate:", err)
		os.Exit(2)
	}
	if len(findings) > 0 {
		fmt.Fprintf(os.Stderr, "backend domain predicate gate failed: %d finding(s)\n", len(findings))
		for _, finding := range findings {
			fmt.Fprintln(os.Stderr, finding)
		}
		os.Exit(1)
	}
	fmt.Println("backend domain predicate gate passed:", *project)
}

// Resolve local method declarations even when running in the container before
// dependencies are downloaded. A package function or a function-valued field
// with the same spelling as a domain method does not qualify.
type project struct {
	fset     *token.FileSet
	files    map[string][]*ast.File
	packages map[string]*types.Package
	info     types.Info
	domain   string
	methods  map[types.Object]bool
	aliases  map[types.Object]ast.Expr
	costs    map[ast.Expr]int
}

func (p *project) Import(path string) (*types.Package, error) {
	if pkg, seen := p.packages[path]; seen {
		if pkg == nil {
			return nil, fmt.Errorf("import cycle at %s", path)
		}
		return pkg, nil
	}
	files := p.files[path]
	if len(files) == 0 {
		return nil, fmt.Errorf("external package %s", path)
	}
	p.packages[path] = nil
	// Full compilation is a separate gate. Unresolved calls count as raw
	// conditions, so a missing dependency can never grant a method exemption.
	config := types.Config{Importer: p, Error: func(error) {}}
	pkg, _ := config.Check(path, p.fset, files, &p.info)
	p.packages[path] = pkg
	return pkg, nil
}

func inspect(root string) ([]string, error) {
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("invalid backend directory %q", root)
	}
	module := "product"
	if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "module" {
				module = strings.Trim(fields[1], "\"")
				break
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	p := project{
		fset:     token.NewFileSet(),
		files:    map[string][]*ast.File{},
		packages: map[string]*types.Package{},
		domain:   module + "/internal/domain/",
		methods:  map[types.Object]bool{},
		aliases:  map[types.Object]ast.Expr{},
		costs:    map[ast.Expr]int{},
		info:     types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}},
	}
	var files []*ast.File
	for _, layer := range []string{"domain", "handlers"} {
		base := filepath.Join(root, "internal", layer)
		err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				if path == base && os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", "testdata", "vendor", "node_modules":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(p.fset, filepath.ToSlash(relative), data, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			name := module + "/" + filepath.ToSlash(filepath.Dir(relative))
			p.files[name] = append(p.files[name], file)
			files = append(files, file)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for path := range p.files {
		if _, err := p.Import(path); err != nil {
			return nil, err
		}
	}
	for _, file := range files {
		p.index(file)
	}
	var findings []string
	for _, file := range files {
		findings = append(findings, p.check(file)...)
	}
	sort.Strings(findings)
	return findings, nil
}

func (p *project) bind(lhs ast.Expr, rhs ast.Expr) {
	id, ok := lhs.(*ast.Ident)
	if !ok {
		return
	}
	obj := p.info.ObjectOf(id)
	if obj == nil {
		return
	}
	if _, seen := p.aliases[obj]; seen {
		rhs = nil
	}
	p.aliases[obj] = rhs
}

// Expand simple aliases and single-expression helpers. Splitting a long
// expression into local booleans or free functions does not change ownership.
func (p *project) index(file *ast.File) {
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncDecl:
			fn, ok := p.info.Defs[n.Name].(*types.Func)
			if !ok || n.Body == nil {
				break
			}
			sig := fn.Signature()
			if sig.Results().Len() != 1 || !types.Identical(sig.Results().At(0).Type(), types.Typ[types.Bool]) {
				break
			}
			if sig.Recv() != nil && strings.HasPrefix(fn.Pkg().Path(), p.domain) {
				p.methods[fn] = true
			} else if len(n.Body.List) == 1 {
				if ret, ok := n.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
					p.aliases[fn] = ret.Results[0]
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == len(n.Values) {
				for i, id := range n.Names {
					p.bind(id, n.Values[i])
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				var rhs ast.Expr
				if len(n.Lhs) == len(n.Rhs) {
					rhs = n.Rhs[i]
				}
				p.bind(lhs, rhs)
			}
		}
		return true
	})
}

func logical(op token.Token) bool { return op == token.LAND || op == token.LOR }

// Memoize shared expressions so repeated aliases cannot double the work.
// A recursive helper is an opaque condition until its cost is known.
func (p *project) raw(expr ast.Expr) int {
	if count, ok := p.costs[expr]; ok {
		return count
	}
	p.costs[expr] = 1
	count := p.count(expr)
	p.costs[expr] = min(count, 1<<20)
	return p.costs[expr]
}

func (p *project) count(expr ast.Expr) int {
	var obj types.Object
	switch n := ast.Unparen(expr).(type) {
	case *ast.UnaryExpr:
		if n.Op == token.NOT {
			return p.raw(n.X)
		}
	case *ast.BinaryExpr:
		if logical(n.Op) {
			return p.raw(n.X) + p.raw(n.Y)
		}
	case *ast.Ident:
		obj = p.info.ObjectOf(n)
	case *ast.CallExpr:
		switch callee := ast.Unparen(n.Fun).(type) {
		case *ast.SelectorExpr:
			if s := p.info.Selections[callee]; s != nil {
				if fn, ok := s.Obj().(*types.Func); ok {
					obj = fn.Origin()
					if p.methods[obj] {
						return 0
					}
				}
			} else {
				obj = p.info.ObjectOf(callee.Sel)
			}
		case *ast.Ident:
			obj = p.info.ObjectOf(callee)
		}
	}
	if rhs := p.aliases[obj]; rhs != nil {
		return p.raw(rhs)
	}
	return 1
}

func returnExpression(stmt ast.Stmt) ast.Expr {
	ret, ok := stmt.(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	return ast.Unparen(ret.Results[0])
}

func boolLiteral(expr ast.Expr) string {
	if id, ok := expr.(*ast.Ident); ok && (id.Name == "false" || id.Name == "true") {
		return id.Name
	}
	return ""
}

func booleanGuard(stmt ast.Stmt) (ast.Expr, string) {
	guard, ok := stmt.(*ast.IfStmt)
	if !ok || guard.Else != nil || len(guard.Body.List) != 1 {
		return nil, ""
	}
	return guard.Cond, boolLiteral(returnExpression(guard.Body.List[0]))
}

// A run of guards returning the same boolean plus the final predicate is
// one decision. Independent branches and distinct errors remain separate.
func (p *project) guards(block *ast.BlockStmt, report func(token.Pos, int)) {
	var first token.Pos
	var outcome string
	count := 0
	for _, stmt := range block.List {
		if cond, value := booleanGuard(stmt); value != "" {
			if outcome != value {
				first, outcome, count = stmt.Pos(), value, 0
			}
			count += p.raw(cond)
			report(first, count)
			continue
		}
		if outcome == "" {
			continue
		}
		if assign, ok := stmt.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE && len(assign.Rhs) == 1 {
			// Reading a field into a local between guards does not split a decision.
			if _, ok := ast.Unparen(assign.Rhs[0]).(*ast.SelectorExpr); ok {
				continue
			}
		}
		if expr := returnExpression(stmt); expr != nil && boolLiteral(expr) == "" {
			report(first, count+p.raw(expr))
		}
		outcome = ""
	}
}

func (p *project) check(file *ast.File) []string {
	var findings []string
	for _, decl := range file.Decls {
		name := "declaration"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			name = fn.Name.Name
		}
		var at token.Pos
		worst := maxRawTerms
		report := func(pos token.Pos, count int) {
			if count > worst {
				at, worst = pos, count
			}
		}
		ast.Inspect(decl, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.BinaryExpr:
				if logical(n.Op) {
					report(n.Pos(), p.raw(n))
				}
			case *ast.BlockStmt:
				p.guards(n, report)
			}
			return true
		})
		if at.IsValid() {
			loc := p.fset.PositionFor(at, false)
			findings = append(findings, fmt.Sprintf("%s: backend.domain.predicate: %s has %d raw conditions (maximum %d). Extract named bool methods on the owning internal/domain type and compose them at the decision site.", loc, name, worst, maxRawTerms))
		}
	}
	return findings
}
