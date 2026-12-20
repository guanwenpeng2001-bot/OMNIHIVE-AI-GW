// Compare upstream preset data with reviewed endpoint shortcuts. Never fetch
// executable plugins or use remote data to change where credentials are sent.
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
)

func main() {
	body, err := os.ReadFile("frontend/src/constants/openAICompatibleBases.json")
	if err != nil {
		log.Fatal(err)
	}
	var reviewed []struct{ ID, URL string }
	if err := json.Unmarshal(body, &reviewed); err != nil {
		log.Fatal(err)
	}
	source, err := parser.ParseFile(token.NewFileSet(), os.Args[1], nil, parser.SkipObjectResolution)
	if err != nil {
		log.Fatal("Unable to read upstream preset format")
	}
	ids := regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	upstream := map[string]string{}
	ast.Inspect(source, func(n ast.Node) bool {
		entry, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var id, chat, kind string
		for _, field := range entry.Elts {
			kv, ok := field.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			if value, ok := kv.Value.(*ast.Ident); ok && key.Name == "Kind" {
				kind = value.Name
			}
			if value, ok := kv.Value.(*ast.BasicLit); ok && value.Kind == token.STRING {
				switch key.Name {
				case "ID":
					id, _ = strconv.Unquote(value.Value)
				case "Chat":
					chat, _ = strconv.Unquote(value.Value)
				}
			}
		}
		u, err := url.Parse(chat)
		if ids.MatchString(id) && (kind == "KindVendor" || kind == "KindRelay") && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
			upstream[id] = chat
		}
		return true
	})
	if len(upstream) == 0 {
		log.Fatal("No HTTPS chat presets found; review upstream format")
	}
	fmt.Println("## Compatible endpoint review")
	changed := false
	for _, preset := range reviewed {
		if upstream[preset.ID] != preset.URL {
			fmt.Printf("- `%s`: URL changed or no longer listed. Verify with the vendor before changing the endpoint.\n", preset.ID)
			changed = true
		}
		delete(upstream, preset.ID)
	}
	var candidates []string
	for id := range upstream {
		candidates = append(candidates, id)
	}
	slices.Sort(candidates)
	fmt.Println("\nOther upstream HTTPS chat presets (may already have native or regional support):")
	for _, id := range candidates {
		fmt.Printf("- `%s`\n", id)
	}
	if changed {
		os.Exit(1)
	}
}
