package match

import (
	"slices"
	"testing"

	"github.com/UnfamousThomas/hop/internal/config"
)

func targets() []config.Target {
	kube := func(name, site, app, env string) config.Target {
		return config.Target{Name: name, Type: "kube", Tags: map[string]string{"site": site, "app": app, "env": env}}
	}
	ssh := func(name, role, n, env string, words ...string) config.Target {
		return config.Target{Name: name, Type: "ssh", Words: words,
			Tags: map[string]string{"app": "example", "role": role, "n": n, "env": env}}
	}
	return []config.Target{
		kube("east-example-api-live", "east", "example-api", "live"),
		kube("east-example-api-dev", "east", "example-api", "dev"),
		kube("west-example-api-live", "west", "example-api", "live"),
		kube("east-example-web-live", "east", "example-web", "live"),
		ssh("example-redis-dev-1", "redis", "1", "dev", "cabernet1"),
		ssh("example-redis-dev-2", "redis", "2", "dev", "sauvignon2"),
		ssh("example-db-live-1", "database", "1", "live", "barolo1"),
	}
}

func matcher() *Matcher {
	aliases := map[string][]string{
		"example-api": {"api"},
		"live":        {"l", "prod"},
		"database":    {"db"},
	}
	canon := map[string]string{}
	for k, vs := range aliases {
		canon[k] = k
		for _, v := range vs {
			canon[v] = k
		}
	}
	return New(func(w string) string {
		if c, ok := canon[w]; ok {
			return c
		}
		return w
	})
}

func names(res []Result) []string {
	var out []string
	for _, r := range res {
		out = append(out, r.Target.Name)
	}
	return out
}

func TestFilter(t *testing.T) {
	tests := []struct {
		name  string
		words []string
		want  []string
	}{
		{"alias and any order", []string{"live", "api", "east"}, []string{"east-example-api-live"}},
		{"separators in one word", []string{"east-example-api-live"}, []string{"east-example-api-live"}},
		{"irregular host name", []string{"cabernet1"}, []string{"example-redis-dev-1"}},
		{"host name by prefix", []string{"sauv"}, []string{"example-redis-dev-2"}},
		{"type narrows", []string{"ssh", "live"}, []string{"example-db-live-1"}},
		{"role alias and number", []string{"db", "1", "prod"}, []string{"example-db-live-1"}},
		{"no match", []string{"api", "example-web"}, nil},
		{"single letter needs exact", []string{"d"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := names(matcher().Filter(targets(), tc.words, nil))
			if !slices.Equal(got, tc.want) {
				t.Errorf("Filter(%v) = %v, want %v", tc.words, got, tc.want)
			}
		})
	}
}

func TestNameWordsOutrankTags(t *testing.T) {
	ts := []config.Target{
		{Name: "x-test", Type: "kube", Tags: map[string]string{"cluster": "x-dev", "env": "test"}},
		{Name: "x-dev", Type: "kube", Tags: map[string]string{"cluster": "x-dev", "env": "dev"}},
	}
	res := matcher().Filter(ts, []string{"dev"}, nil)
	if len(res) != 2 || res[0].Target.Name != "x-dev" || res[0].Score <= res[1].Score {
		t.Fatalf("results = %+v", res)
	}
}

func TestRecencyBreaksTies(t *testing.T) {
	rank := func(name string) int {
		if name == "example-redis-dev-2" {
			return 5
		}
		return 0
	}
	got := names(matcher().Filter(targets(), []string{"redis", "dev"}, rank))
	if want := []string{"example-redis-dev-2", "example-redis-dev-1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSuggest(t *testing.T) {
	got := matcher().Suggest(targets(), []string{"api", "east"})
	for _, want := range []string{"live", "dev", "kube"} {
		if !slices.Contains(got, want) {
			t.Errorf("Suggest missing %q in %v", want, got)
		}
	}
	for _, bad := range []string{"example-api", "east", "ssh", "redis"} {
		if slices.Contains(got, bad) {
			t.Errorf("Suggest must not offer %q in %v", bad, got)
		}
	}
}

func TestSplit(t *testing.T) {
	got := Split("Cabernet1-Foo")
	for _, want := range []string{"cabernet1-foo", "cabernet1", "foo", "cabernet", "1"} {
		if !slices.Contains(got, want) {
			t.Errorf("Split missing %q in %v", want, got)
		}
	}
}
