package prove

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestFXMemberRepair(t *testing.T) {
	for _, tc := range []struct {
		path, name, member, src, init string
		line                          int
	}{
		{"cart.py", "Cart().total", "Cart().add", `class Cart:
    def __init__(self, units):
        self.units = units
    def add(self, amount):
        if amount < 0:
            raise ValueError("invalid amount")
        self.units += amount
    def total(self):
        return self.units >= 77
    def _hidden(self): pass
    @staticmethod
    def skip(self): pass
`, `[11]`, 9},
		{"cart.mjs", "Cart.prototype.total", "Cart.prototype.add", `export class Cart {
  constructor(units) { this.units = units }
  add(amount) { if (amount < 0) throw Error('invalid amount'); this.units += amount }
  total() {
    return this.units >= 77
  }
  static skip() {}
}
`, `[11]`, 5},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var prompts []fxRequest
			proposal := func(amount string) string {
				return `{"path":"` + tc.path + `","function":"` + tc.name + `","args":[` + tc.init + `],"setup":[{"function":"` + tc.member + `","args":[` + tc.init + `,` + amount + `]}]}`
			}
			b := newTestFXBridge(t, func(_ context.Context, data []byte) ([]byte, error) {
				var req fxRequest
				if err := json.Unmarshal(data, &req); err != nil {
					return nil, err
				}
				prompts = append(prompts, req)
				switch req.Round {
				case 1:
					return json.Marshal(fxAction{"inspect", true, []string{}})
				case 2:
					return json.Marshal(fxAction{"sequence", false, []string{proposal("-1")}})
				default:
					return json.Marshal(fxAction{"sequence", false, []string{proposal("66")}})
				}
			})
			x := b.agent
			x.options.Trust = true
			x.options.AIRounds = 3
			x.options.fxPath = os.Getenv("CI_KIT_TEST_FX")
			x.Sources = map[string]int{}
			x.roots = [2]string{t.TempDir(), t.TempDir()}
			writeExcerptFile(t, x.roots[0], tc.path, tc.src)
			writeExcerptFile(t, x.roots[1], tc.path, strings.Replace(tc.src, ">=", ">", 1))
			edits := []Edit{{tc.path, tc.line, 1, tc.line, 1}}
			excerpts := aiExcerpts(x.ctx, x.roots, edits)
			p := prepareAI(excerpts)
			p.members = map[string][]fxMember{}
			p.callers = fxContextWithMembers(x.ctx, x.roots, excerpts, p.members)
			p.register(Target{Path: tc.path, Name: tc.name}, 0)
			x.Coverage = []Coverage{{Path: tc.path, Function: tc.name}}
			x.plan = p
			if x.options.fxPath != "" {
				x.investigate(p)
			} else {
				for i := 0; i < 3; i++ {
					a := x.decide(x.ctx)
					if a == nil {
						t.Fatalf("round %d: %s %s", i, encode(x.AI), encode(prompts))
					}
					if _, err := x.probe([]byte(encode(a))); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(prompts) != 3 || len(prompts[0].Setups) != 0 || len(prompts[1].Setups) != 1 || prompts[1].Setups[0].Function != tc.member || len(prompts[2].Feedback) != 1 || prompts[2].Feedback[0].Status != "base_prior_call_failed" || prompts[2].Feedback[0].SetupStep != 1 || x.Compared != 1 || len(x.Changes) != 1 || x.Changes[0].Before.Value != true || x.Changes[0].After.Value != false {
				t.Fatalf("expected verified setup repair: %s %s", encode(x.Report), encode(prompts))
			}
			if tc.path == "cart.py" {
				ctx := encode(prompts[1].Context)
				if !strings.Contains(ctx, "if amount") || strings.Contains(ctx, "invalid amount") || prompts[2].Feedback[0].Rejection != "domain" {
					t.Fatal(ctx, prompts[2].Feedback)
				}
			}
			c := x.Changes[0]
			_, token, _ := strings.Cut(c.Replay, " --replay ")
			cases, err := readCases(Options{Replay: token}, "replay")
			if err != nil || len(cases) != 1 || inputKey(cases[0].Input) != inputKey(c.Input) {
				t.Fatal("lost setup", err)
			}
			results, reason := pair(pairedContext(x.ctx, 3), x.roots, Target{Path: tc.path, Name: tc.name}, []Input{cases[0].Input})
			if reason != "" || results[0][0].Value != true || results[1][0].Value != false {
				t.Fatal("failed replay", reason)
			}
		})
	}
}

func TestFXSetupScope(t *testing.T) {
	const valid = `{"path":"x.py","function":"A().check","args":[{"args":[3]}],"setup":[{"function":"A().load","args":[{"args":[3]},4]}]}`
	menu := []fxSetup{{Path: "x.py", Target: "A().check", Function: "A().load"}}
	allowed := map[string]int{"x.py\x00A().check": 0, "x.py\x00B().check": 1}
	if _, ok := fxStateCall(valid, allowed, menu); !ok {
		t.Fatal("setup unavailable")
	}
	if _, ok := fxCall(valid, allowed); ok {
		t.Fatal("accepted before inspection")
	}
	for _, raw := range []string{
		strings.Replace(valid, "A().check", "B().check", 1),
		strings.Replace(valid, "A().load", "A().other", 1),
		strings.Replace(valid, "[3]", "[5]", 1),
		strings.Replace(valid, "A().check", "A().load", 1),
		strings.Replace(valid, "[3]", "[{\"$new\":\"Other\"}]", 1),
	} {
		if _, ok := fxStateCall(raw, allowed, menu); ok {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestFXConstructorSetup(t *testing.T) {
	const src = `package sample
type Basket struct{ units int }
func NewBasket(n int) *Basket { return &Basket{units:n} }
func (b *Basket) Accepts(n int) bool { return b.units + n <= 71 }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	writeExcerptFile(t, roots[0], "demo.go", src)
	writeExcerptFile(t, roots[1], "demo.go", strings.Replace(src, "<=", "<", 1))
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "demo.go", []int{4})
	if err != nil || len(targets) != 1 {
		t.Fatal(err, len(targets))
	}
	excerpts := aiExcerpts(ctx, roots, []Edit{{"demo.go", 4, 1, 4, 1}})
	p := prepareAI(excerpts)
	p.members = map[string][]fxMember{}
	p.callers = fxContextWithMembers(ctx, roots, excerpts, p.members)
	p.register(targets[0], 0)
	coverage := []Coverage{{Path: "demo.go", Function: "Basket.Accepts"}}
	allowed := map[string]int{"demo.go\x00Basket.Accepts": 0}
	if len(p.stateMenu(coverage, allowed)) != 0 {
		t.Fatal("missing local evidence")
	}
	p.remember(0, targets[0].Inputs)
	menu := p.stateMenu(coverage, allowed)
	const raw = `{"path":"demo.go","function":"Basket.Accepts","args":[[29],42],"kwargs":{"$new":"NewBasket"}}`
	c, ok := fxStateCall(raw, allowed, menu)
	if !ok {
		t.Fatal("missing constructor", menu)
	}
	for _, bad := range []string{
		strings.Replace(raw, "NewBasket", "NewOther", 1),
		strings.Replace(raw, "[29]", "29", 1),
		strings.Replace(raw, "[29]", "[1,2,3,4,5]", 1),
		strings.Replace(raw, "$new", "$observe", 1),
		strings.Replace(raw, "$new", "$new\":\"NewBasket\",\"$writer", 1),
	} {
		if _, ok := fxStateCall(bad, allowed, menu); ok {
			t.Errorf("accepted %s", bad)
		}
	}
	result, reason := pair(ctx, roots, targets[0], []Input{c.Input})
	if reason != "" || result[0][0].Value != true || result[1][0].Value != false {
		t.Fatal("wrong comparison", reason, encode(result))
	}
}
