package prove

import (
	"bytes"
	"encoding/json"
	"errors"
)

// A Python dict or JS object can be iterated in insertion order. Keep the
// original representation when a Go map round trip would reorder an argument.
// Scalar values stay typed for boundary generation and mention matching.
func preserveObjectOrder(args []any, raw []json.RawMessage) error {
	if len(args) != len(raw) {
		return errors.New("inconsistent args")
	}
	for i, v := range args {
		switch v.(type) {
		case map[string]any, []any:
			if encode(v) != encode(raw[i]) {
				args[i] = raw[i]
			}
		}
	}
	return nil
}

type rawCall struct {
	Args   []json.RawMessage `json:"args"`
	Kwargs json.RawMessage   `json:"kwargs"`
}

func (c *Case) UnmarshalJSON(data []byte) error {
	if len(data) > 32768 {
		return errors.New("case exceeds 32 KiB")
	}
	type plain Case
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode((*plain)(c)); err != nil {
		return err
	}
	var raw struct {
		rawCall
		Setup     []rawCall           `json:"setup"`
		PriorArgs [][]json.RawMessage `json:"prior_args"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(c.Setup) != len(raw.Setup) || len(c.PriorArgs) != len(raw.PriorArgs) {
		return errors.New("inconsistent setup")
	}
	if err := preserveObjectOrder(c.Args, raw.Args); err != nil {
		return err
	}
	if len(c.Kwargs) > 0 && encode(c.Kwargs) != encode(raw.Kwargs) {
		c.rawKeywords = raw.Kwargs
	}
	for i := range c.Setup {
		step := &c.Setup[i]
		if err := preserveObjectOrder(step.Args, raw.Setup[i].Args); err != nil {
			return err
		}
		if len(step.Kwargs) > 0 && encode(step.Kwargs) != encode(raw.Setup[i].Kwargs) {
			step.rawKeywords = raw.Setup[i].Kwargs
		}
	}
	for i, args := range c.PriorArgs {
		if err := preserveObjectOrder(args, raw.PriorArgs[i]); err != nil {
			return err
		}
	}
	return nil
}

func (in Input) keywords() any {
	if len(in.rawKeywords) > 0 {
		return in.rawKeywords
	}
	if len(in.Kwargs) > 0 {
		return in.Kwargs
	}
	return nil
}

// Input is embedded into Case, so both must expose the same flattened wire
// format. Only the top-level keyword object needs a raw representation here.
func (c Case) MarshalJSON() ([]byte, error) {
	type fields Input
	return json.Marshal(struct {
		Path     string `json:"path,omitempty"`
		Function string `json:"function,omitempty"`
		fields
		Kwargs any `json:"kwargs,omitempty"`
	}{c.Path, c.Function, fields(c.Input), c.keywords()})
}
func (in Input) MarshalJSON() ([]byte, error) { return (Case{Input: in}).MarshalJSON() }

func (s SetupCall) MarshalJSON() ([]byte, error) {
	return (Case{Function: s.Function, Input: Input{Args: s.Args, Kwargs: s.Kwargs, rawKeywords: s.rawKeywords}}).MarshalJSON()
}

// swapKeyword changes a single value without sorting the caller's other
// keywords or a nested dictionary. The bytes come from a validated input.
func swapKeyword(object json.RawMessage, key string, value json.RawMessage) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(object))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	for dec.More() {
		name, err := dec.Token()
		var raw json.RawMessage
		if err != nil || dec.Decode(&raw) != nil {
			return nil
		}
		if name == key {
			end := int(dec.InputOffset())
			out := append(json.RawMessage{}, object[:end-len(raw)]...)
			out = append(out, value...)
			return append(out, object[end:]...)
		}
	}
	return nil
}
