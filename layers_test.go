package smartcache

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// layerSample is the value type the completeness test instantiates Cache over.
type layerSample struct{ N int }

// cacheReceiverFields are the Cache fields that only cachelayer.go may select.
var cacheReceiverFields = map[string]bool{
	"store": true, "batch": true, "prefixStore": true, "prefixAlias": true, "aliasOps": true, "codec": true,
}

// callbackNames are the caller-supplied Callbacks that only callbacks.go may invoke.
var callbackNames = map[string]bool{
	"loader": true, "writer": true, "deleter": true, "keysDeleter": true, "loadMissing": true,
}

// parsePackageFiles parses the non-test Go files of the package directory.
func parsePackageFiles(t *testing.T) (fset *token.FileSet, files map[string]*ast.File) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	fset = token.NewFileSet()
	files = make(map[string]*ast.File)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		files[name] = f
	}
	return fset, files
}

// TestLayers_StoreAccessOnlyInCacheLayer fails when a file other than cachelayer.go selects a store field on the
// Cache receiver. Every store, batch, prefix, alias, and codec access must go through the cache layer.
func TestLayers_StoreAccessOnlyInCacheLayer(t *testing.T) {
	fset, files := parsePackageFiles(t)
	for name, f := range files {
		if filepath.Base(name) == "cachelayer.go" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok || recv.Name != "c" || !cacheReceiverFields[sel.Sel.Name] {
				return true
			}
			pos := fset.Position(sel.Pos())
			t.Errorf("%s:%d: c.%s is used outside cachelayer.go; route it through the cache layer", filepath.Base(pos.Filename), pos.Line, sel.Sel.Name)
			return true
		})
	}
}

// TestLayers_CallbacksOnlyInCallbacksFile fails when a file other than callbacks.go calls a caller-supplied Callback.
// Callbacks run through the source of truth layer, so their results are never mixed with cache-layer handling.
func TestLayers_CallbacksOnlyInCallbacksFile(t *testing.T) {
	fset, files := parsePackageFiles(t)
	for name, f := range files {
		if filepath.Base(name) == "callbacks.go" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || !callbackNames[fn.Name] {
				return true
			}
			pos := fset.Position(call.Pos())
			t.Errorf("%s:%d: callback %s is called outside callbacks.go; call it through the source of truth layer", filepath.Base(pos.Filename), pos.Line, fn.Name)
			return true
		})
	}
}

// TestLayers_TolerateReadOnlyInReport fails when the TolerateCacheFailures setting is used outside its two allowed
// places. report.go is the only file that reads it. manager.go may use it only as the key that Register copies
// the manager's value into the cache options.
func TestLayers_TolerateReadOnlyInReport(t *testing.T) {
	const name = "TolerateCacheFailures"
	fset, files := parsePackageFiles(t)
	for path, f := range files {
		base := filepath.Base(path)
		if base == "report.go" {
			continue
		}
		allowedKey := base == "manager.go"
		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := node.Key.(*ast.Ident); ok && key.Name == name && allowedKey {
					return true
				}
				if key, ok := node.Key.(*ast.Ident); ok && key.Name == name {
					pos := fset.Position(node.Pos())
					t.Errorf("%s:%d: %s is set outside manager.go's Register copy", base, pos.Line, name)
				}
			case *ast.SelectorExpr:
				if node.Sel.Name == name {
					pos := fset.Position(node.Pos())
					t.Errorf("%s:%d: %s is read outside report.go; decide cache failures only in resolve", base, pos.Line, name)
				}
			}
			return true
		})
	}
}

// cacheMethodKinds lists every exported Cache method and the kind of cache-layer work it does. A method added to
// Cache must be listed here, so its error behaviour is decided when it is added.
var cacheMethodKinds = map[string]string{
	"GetByKey":          "read-through read, populate",
	"GetManyByKey":      "batch read, populate",
	"GetByAlias":        "alias read-through, populate",
	"PutByKey":          "source-of-truth-first write",
	"Put":               "value-derived source-of-truth-first write",
	"PutAliased":        "alias source-of-truth-first write",
	"SetByKey":          "cache-only write",
	"Set":               "value-derived cache-only write",
	"SetAliased":        "alias cache-only write",
	"DeleteByKey":       "delete callback, evict",
	"Delete":            "value-derived delete callback, evict",
	"DeleteManyByKey":   "keys delete callback, evict",
	"DeleteByAlias":     "alias delete callback, evict",
	"DeleteByKeyPrefix": "prefix delete callback, prefix evict",
	"EvictByKey":        "cache-only evict",
	"EvictManyByKey":    "cache-only evict",
	"Evict":             "value-derived cache-only evict",
	"EvictByAlias":      "alias cache-only evict",
	"EvictByKeyPrefix":  "cache-only prefix evict",
}

// TestLayers_EveryCacheMethodIsDecided fails when an exported Cache method is missing from cacheMethodKinds, and
// when the table lists a method that no longer exists.
func TestLayers_EveryCacheMethodIsDecided(t *testing.T) {
	typ := reflect.TypeOf(&Cache[layerSample]{})
	exported := map[string]bool{}
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		exported[name] = true
		if _, ok := cacheMethodKinds[name]; !ok {
			t.Errorf("Cache.%s has no entry in cacheMethodKinds: decide its error behaviour and list it", name)
		}
	}
	for name := range cacheMethodKinds {
		if !exported[name] {
			t.Errorf("cacheMethodKinds lists %s, which is not an exported Cache method", name)
		}
	}
}
