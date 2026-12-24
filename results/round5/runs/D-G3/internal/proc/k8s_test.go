package proc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
)

// Fake API server: discovery for v1 and apps/v1, 404 on get, echo on create.
func TestRapidK8sManifests(t *testing.T) {
	root := t.TempDir()
	var created []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"v1","resources":[{"name":"configmaps","kind":"ConfigMap","namespaced":true}]}`)
		case r.URL.Path == "/apis/apps/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`)
		case r.Method == "POST":
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			created = append(created, fmt.Sprint(m["kind"]))
			w.WriteHeader(201)
			_, _ = w.Write(b)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}))
	defer s.Close()
	kc := filepath.Join(root, "kc")
	_ = os.WriteFile(kc, []byte(`{"apiVersion":"v1","kind":"Config","current-context":"c","contexts":[{"name":"c","context":{"cluster":"k","user":"u"}}],"clusters":[{"name":"k","cluster":{"server":"`+s.URL+`"}}],"users":[{"name":"u","user":{}}]}`), 0o600)
	t.Setenv("KUBECONFIG", kc)
	docs := map[string]string{
		"cm":         "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n",
		"deploy":     "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: b}\nspec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}}}\n",
		"deployExpr": "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: c}\nspec: {selector: {matchExpressions: [{key: a, operator: Exists}]}, template: {metadata: {labels: {a: b}}}}\n",
		"empty":      "# only a comment\n",
	}
	i := 0
	rapid.Check(t, func(t *rapid.T) {
		i++
		created = nil
		ks := rapid.SliceOfN(rapid.SampledFrom(k8sDocs()), 1, 3).Draw(t, "docs")
		var parts []string
		want := 0
		for _, k := range ks {
			parts = append(parts, docs[k])
			if k != "empty" {
				want++
			}
		}
		f := filepath.Join(root, fmt.Sprintf("m%d.yaml", i))
		_ = os.WriteFile(f, []byte(strings.Join(parts, "\n---\n")), 0o644)
		p := New("t", types.Task{Manifests: types.Strings{f}}, log.New(io.Discard, "", 0), types.Spec{})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("PANIC: %v", r)
				}
			}()
			err = p.Run(ctx, io.Discard, io.Discard)
		}()
		if err != nil || len(created) != want {
			t.Fatalf("docs %v: err=%v, created %v", ks, err, created)
		}
	})
}

// K8S_NOEXPR=1 leaves the known panic out so that rapid can look further.
func k8sDocs() []string {
	if os.Getenv("K8S_NOEXPR") != "" {
		return []string{"cm", "deploy", "empty"}
	}
	return []string{"cm", "deploy", "deployExpr", "empty"}
}
