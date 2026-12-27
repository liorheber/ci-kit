package prove

import (
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/review"
)

// fxCall is for the opt-in agent only. Keep ordinary model and proposal
// calls on the narrower aiCall protocol. Check the exact keys before Go's
// case-insensitive struct decoder and preserve the original argument order.
func fxCall(raw string, allowed map[string]int) (Case, bool) {
	return fxStateCall(raw, allowed, nil)
}

func fxStateCall(raw string, allowed map[string]int, menu []fxSetup) (Case, bool) {
	if len(raw) > 4096 || !utf8.ValidString(raw) || review.Sensitive(raw) {
		return Case{}, false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	// Enter below aiValue's plain-call envelope. It still checks nested
	// depth, duplicate names and sensitive text after JSON unescaping.
	var c Case
	if !aiValue(dec, 1) || json.Unmarshal([]byte(raw), &c) != nil || c.validate() != nil {
		return Case{}, false
	}
	dec = json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var call map[string]any
	if dec.Decode(&call) != nil {
		return Case{}, false
	}
	v := fxValidation{python: strings.HasSuffix(c.Path, ".py"), typed: c.Typed}
	if c.Typed && !v.python {
		// Native descriptors are only valid on direct calls. Never let
		// them construct a receiver or change the meaning of setup calls.
		if strings.ContainsAny(c.Function, ".()") || len(c.Setup)+len(c.PriorArgs) != 0 {
			return Case{}, false
		}
		v.native = filepath.Ext(c.Path)
	}
	listed := func(name string) bool {
		_, ok := allowed[c.Path+"\x00"+name]
		return ok && targetName.MatchString(name)
	}
	if !listed(c.Function) || !v.arguments(c.Function, call["args"], c.Args) {
		return Case{}, false
	}
	for k, value := range call {
		switch k {
		case "path", "function", "args":
		case "kwargs":
			if filepath.Ext(c.Path) == ".go" {
				obj, _ := value.(map[string]any)
				name, _ := obj["$new"].(string)
				if len(obj) != 1 || name == "" || c.Typed || len(c.Setup)+len(c.PriorArgs) > 0 || len(c.Args) == 0 ||
					!slices.Contains(menu, fxSetup{Path: c.Path, Target: c.Function, Constructor: name}) {
					return Case{}, false
				}
				if args, ok := call["args"].([]any)[0].([]any); !ok || len(args) > 4 {
					return Case{}, false
				}
			} else if !v.keywords(value) {
				return Case{}, false
			}
		case "typed":
			if value != true {
				return Case{}, false
			}
		case "setup":
			steps, ok := value.([]any)
			if !ok || len(steps) == 0 || len(steps) > 4 || len(steps) != len(c.Setup) {
				return Case{}, false
			}
			for i, step := range steps {
				obj, ok := step.(map[string]any)
				name := c.Setup[i].Function
				if !ok || !v.arguments(name, obj["args"], c.Setup[i].Args) {
					return Case{}, false
				}
				if !listed(name) && (!slices.Contains(menu, fxSetup{Path: c.Path, Target: c.Function, Function: name}) || !sameFXReceiver(c, c.Setup[i])) {
					return Case{}, false
				}
				for field, arg := range obj {
					if field != "function" && field != "args" && !(field == "kwargs" && v.keywords(arg)) {
						return Case{}, false
					}
				}
			}
		case "prior_args":
			steps, ok := value.([]any)
			if !ok || len(steps) == 0 || len(steps) > 4 || len(steps) != len(c.PriorArgs) {
				return Case{}, false
			}
			for i, args := range steps {
				if !v.arguments(c.Function, args, c.PriorArgs[i]) {
					return Case{}, false
				}
			}
		default:
			return Case{}, false
		}
	}
	if v.typed && v.fixtures == 0 {
		return Case{}, false
	}
	c.Source = "ai"
	return c, true
}

type fxValidation struct {
	native        string
	python, typed bool
	fixtures      int
}

func (v *fxValidation) arguments(name string, raw any, ordered []any) bool {
	args, ok := raw.([]any)
	if !ok || len(args) != len(ordered) {
		return false
	}
	if v.native != "" {
		for _, arg := range args {
			if obj, ok := arg.(map[string]any); ok && v.nativeFixture(obj) {
				v.fixtures++
				if v.fixtures > 16 {
					return false
				}
			} else if !v.value(arg) {
				return false
			}
		}
		return true
	}
	if v.python && strings.Contains(name, "().") {
		// Do not let a receiver argument select a context-manager method.
		if len(args) == 0 {
			return false
		}
		// An array is the cross-language shorthand for positional
		// construction. Expand the order-preserving copy for replay, but
		// validate every field of the original before accepting it.
		if positional, ok := args[0].([]any); ok {
			ordered[0] = map[string]any{"args": ordered[0]}
			args[0] = map[string]any{"args": positional}
		}
		init, _ := args[0].(map[string]any)
		if _, ok := init["args"].([]any); !ok {
			return false
		}
		for k, value := range init {
			if k != "args" && !(k == "kwargs" && v.keywords(value)) {
				return false
			}
		}
		if !v.value(init["args"]) {
			return false
		}
		args = args[1:]
	}
	return v.value(args)
}

func (v *fxValidation) keywords(raw any) bool {
	kw, ok := raw.(map[string]any)
	if !ok || !v.python {
		return false
	}
	for k := range kw {
		if strings.HasPrefix(k, "$") {
			return false
		}
	}
	return v.value(kw)
}

// Restrict clock syntax to the intersection of RFC3339 and Python 3.9.
var fxInstant = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{3}([0-9]{3})?)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
var fxDecimal = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

func (v *fxValidation) value(data any) bool {
	switch x := data.(type) {
	case []any:
		for _, element := range x {
			if !v.value(element) {
				return false
			}
		}
	case map[string]any:
		for k, arg := range x {
			if strings.HasPrefix(k, "$") {
				v.fixtures++
				return v.python && v.typed && len(x) == 1 && v.fixtures <= 16 && v.fixture(k, arg)
			}
			if excerptCredential(k+"=") || !v.value(arg) {
				return false
			}
		}
	}
	return true
}

func (v *fxValidation) fixture(tag string, value any) bool {
	if tag == "$iterator" {
		items, ok := value.([]any)
		return ok && len(items) <= 32 && v.value(items)
	}
	s, ok := value.(string)
	if !ok {
		return false
	}
	switch tag {
	case "$clock", "$date":
		layout := time.RFC3339
		if tag == "$date" {
			layout = time.DateOnly
		} else if !fxInstant.MatchString(s) {
			return false
		}
		t, err := time.Parse(layout, s)
		return err == nil && t.Year() > 0
	case "$bytes":
		raw, err := hex.DecodeString(s)
		return err == nil && len(raw) <= 512 && !review.Sensitive(string(raw))
	case "$decimal":
		return len(s) <= 128 && fxDecimal.MatchString(s)
	}
	return false
}

// Only the positional argument itself can introduce a native fixture.
// Reject collections, null values, multiple tags and nested instructions.
func (v *fxValidation) nativeFixture(obj map[string]any) bool {
	switch v.native {
	case ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		return len(obj) == 1 && obj["$callback"] == "trace"
	case ".go":
		if len(obj) == 2 {
			typ, ok := obj["$as"].(string)
			typ = strings.TrimPrefix(typ, "*")
			return ok && typ != "" && fxGoScalar(typ, obj["value"])
		}
		if len(obj) == 1 {
			for tag, arg := range obj {
				if tag == "$settable" || tag == "$pointer" {
					return fxGoScalar("", arg)
				}
			}
		}
	}
	return false
}

// Match the adapter's scalar conversion before offering an action to fx.
// Parse numbers from their original tokens, including large unsigned values.
func fxGoScalar(typ string, value any) bool {
	switch n := value.(type) {
	case bool:
		return typ == "bool" || typ == ""
	case string:
		return typ == "string" || typ == ""
	case json.Number:
		s := n.String()
		switch typ {
		case "":
			if strings.ContainsAny(s, ".eE") {
				_, err := strconv.ParseFloat(s, 64)
				return err == nil
			}
			if strings.HasPrefix(s, "-") {
				_, err := strconv.ParseInt(s, 10, 64)
				return err == nil
			}
			_, err := strconv.ParseUint(s, 10, 64)
			return err == nil
		case "float32", "float64":
			bits, _ := strconv.Atoi(typ[5:])
			_, err := strconv.ParseFloat(s, bits)
			return err == nil
		case "byte":
			typ = "uint8"
		case "rune":
			typ = "int32"
		}
		switch typ {
		case "int", "int8", "int16", "int32", "int64":
			bits, _ := strconv.Atoi(typ[3:])
			_, err := strconv.ParseInt(s, 10, bits)
			return err == nil
		case "uint", "uint8", "uint16", "uint32", "uint64":
			bits, _ := strconv.Atoi(typ[4:])
			_, err := strconv.ParseUint(s, 10, bits)
			return err == nil
		}
	}
	return false
}
