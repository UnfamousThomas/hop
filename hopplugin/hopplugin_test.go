package hopplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type echoPlugin struct{}

func (echoPlugin) Info() Info {
	return Info{Name: "echo", Fields: []Field{{Name: "message", Required: true}}}
}

func (echoPlugin) Validate(_ context.Context, req ValidateRequest) (ValidateResponse, error) {
	var resp ValidateResponse
	for _, t := range req.Targets {
		if Fields(t.Fields).String("message") == "" {
			resp.Errors = append(resp.Errors, TargetError{Target: t.Name, Message: "empty"})
		}
	}
	return resp, nil
}

func (echoPlugin) Plan(_ context.Context, req PlanRequest) (Plan, error) {
	if req.Action == "boom" {
		return Plan{}, context.DeadlineExceeded
	}
	return Plan{Kind: KindExec, Argv: []string{"echo", Fields(req.Target.Fields).String("message")}}, nil
}

func run(t *testing.T, stdin string, args ...string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = Main(context.Background(), echoPlugin{}, args, strings.NewReader(stdin), &o, &e)
	return code, o.String(), e.String()
}

func TestInfoSetsProtocol(t *testing.T) {
	code, out, _ := run(t, "", "info")
	var info Info
	if err := json.Unmarshal([]byte(out), &info); err != nil || code != 0 {
		t.Fatalf("code %d, out %q, err %v", code, out, err)
	}
	if info.Protocol != ProtocolVersion || info.Name != "echo" {
		t.Errorf("info = %+v", info)
	}
}

func TestPlanRoundTrip(t *testing.T) {
	req, _ := json.Marshal(PlanRequest{Target: Target{Name: "x", Fields: map[string]any{"message": "hi"}}})
	code, out, errs := run(t, string(req), "plan")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errs)
	}
	var plan Plan
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Kind != KindExec || len(plan.Argv) != 2 || plan.Argv[1] != "hi" {
		t.Errorf("plan = %+v", plan)
	}
}

func TestErrorsGoToStderrWithExitCode(t *testing.T) {
	req, _ := json.Marshal(PlanRequest{Action: "boom"})
	code, out, errs := run(t, string(req), "plan")
	if code != 1 || out != "" || !strings.Contains(errs, "error:") {
		t.Errorf("code %d, out %q, err %q", code, out, errs)
	}
	if code, _, errs := run(t, "{not json", "plan"); code != 1 || !strings.Contains(errs, "decode request") {
		t.Errorf("bad json: code %d, %q", code, errs)
	}
}

func TestOptionalCapabilitiesAreRefused(t *testing.T) {
	for _, method := range []string{"import", "check", "command"} {
		code, _, errs := run(t, "{}", method, "x")
		if code != 1 || !strings.Contains(errs, "does not support") {
			t.Errorf("%s: code %d, %q", method, code, errs)
		}
	}
	if code, _, _ := run(t, "", "nonsense"); code != 2 {
		t.Errorf("unknown method code = %d", code)
	}
	if code, _, _ := run(t, ""); code != 2 {
		t.Errorf("no method code = %d", code)
	}
}

func TestFields(t *testing.T) {
	f := Fields{
		"s": "x", "n": 22, "b": true, "list": []any{"a", 2}, "m": map[string]any{"k": 1},
		"str": "yes", "empty": nil,
	}
	if f.String("s") != "x" || f.String("n") != "22" || f.String("missing") != "" || f.String("list") != "" {
		t.Errorf("String broken: %q %q", f.String("n"), f.String("list"))
	}
	if got := f.Strings("list"); len(got) != 2 || got[1] != "2" {
		t.Errorf("Strings(list) = %v", got)
	}
	if got := f.Strings("s"); len(got) != 1 || got[0] != "x" {
		t.Errorf("Strings(scalar) = %v", got)
	}
	if got := f.Map("m"); got["k"] != "1" {
		t.Errorf("Map = %v", got)
	}
	if !f.Bool("b") || !f.Bool("str") || f.Bool("s") || f.Bool("missing") {
		t.Error("Bool broken")
	}
}

func TestValidColor(t *testing.T) {
	for c, want := range map[string]bool{
		"0": true, "4": true, "255": true, "256": false, "-1": false, "": false,
		"#00aaff": true, "#00AAFF": true, "#0af": false, "#00aaffgg": false, "#gggggg": false, "blue": false,
	} {
		if got := ValidColor(c); got != want {
			t.Errorf("ValidColor(%q) = %v, want %v", c, got, want)
		}
	}
}
