package match

import (
	"slices"
	"testing"

	"github.com/UnfamousThomas/hop/internal/config"
)

func targets() []config.Target {
	kube := func(name, site, app, env string) config.Target {
		return config.Target{Name: name, Type: config.TypeKube, Tags: map[string]string{"site": site, "app": app, "env": env}}
	}
	ssh := func(name, role, n, env string, words ...string) config.Target {
		return config.Target{Name: name, Type: config.TypeSSH, Words: words,
			Tags: map[string]string{"app": "som", "role": role, "n": n, "env": env}}
	}
	return []config.Target{
		kube("adr-numbermanagement-live", "adr", "numbermanagement", "live"),
		kube("adr-numbermanagement-dev", "adr", "numbermanagement", "dev"),
		kube("mus-numbermanagement-live", "mus", "numbermanagement", "live"),
		kube("adr-ressapi-live", "adr", "ressapi", "live"),
		ssh("som-redis-dev-1", "redis", "1", "dev", "cabernet1"),
		ssh("som-redis-dev-2", "redis", "2", "dev", "sauvignon2"),
		ssh("som-db-live-1", "database", "1", "live", "barolo1"),
	}
}

func matcher() *Matcher {
	aliases := map[string][]string{
		"numbermanagement": {"nm"},
		"live":             {"l", "prod"},
		"database":         {"db"},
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
		{"alias and any order", []string{"live", "nm", "adr"}, []string{"adr-numbermanagement-live"}},
		{"separators in one word", []string{"adr-numbermanagement-live"}, []string{"adr-numbermanagement-live"}},
		{"irregular host name", []string{"cabernet1"}, []string{"som-redis-dev-1"}},
		{"host name by prefix", []string{"sauv"}, []string{"som-redis-dev-2"}},
		{"type narrows", []string{"ssh", "live"}, []string{"som-db-live-1"}},
		{"role alias and number", []string{"db", "1", "prod"}, []string{"som-db-live-1"}},
		{"no match", []string{"nm", "ressapi"}, nil},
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
		if name == "som-redis-dev-2" {
			return 5
		}
		return 0
	}
	got := names(matcher().Filter(targets(), []string{"redis", "dev"}, rank))
	if want := []string{"som-redis-dev-2", "som-redis-dev-1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSuggest(t *testing.T) {
	got := matcher().Suggest(targets(), []string{"nm", "adr"})
	for _, want := range []string{"live", "dev", "kube"} {
		if !slices.Contains(got, want) {
			t.Errorf("Suggest missing %q in %v", want, got)
		}
	}
	for _, bad := range []string{"numbermanagement", "adr", "ssh", "redis"} {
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
