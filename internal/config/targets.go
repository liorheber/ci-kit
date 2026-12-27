package config

import (
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/globx"
)

// Targets let a policy retarget a loaded rule without copying its implementation.
type lintTarget struct {
	Paths     []string `yaml:"paths"`
	FileTypes []string `yaml:"file_types"`
	Exclude   []string `yaml:"exclude"`
}

func validateTarget(id string, paths, types, exclude []string) error {
	for _, patterns := range [][]string{paths, exclude} {
		for _, p := range patterns {
			if !globx.Valid(p) {
				return fmt.Errorf("%s: invalid path pattern %q", id, p)
			}
		}
	}
	for _, t := range types {
		if strings.TrimPrefix(t, ".") == "" || strings.TrimSpace(t) != t || strings.ContainsAny(t, `/\*?{},`) {
			return fmt.Errorf("%s: invalid file_types extension %q, use paths for globs", id, t)
		}
	}
	return nil
}

func configureTargets(cfg *File, overrides map[string]lintTarget) error {
	if err := validateTarget("lint", nil, cfg.FileTypes, cfg.Ignore); err != nil {
		return err
	}
	applied := map[string]bool{}
	apply := func(id string, paths, types, exclude, trigger *[]string) error {
		if target, ok := overrides[id]; ok {
			if applied[id] {
				return fmt.Errorf("targets: ambiguous rule %q", id)
			}
			if len(target.Paths)+len(target.FileTypes) == 0 && target.Exclude == nil {
				return fmt.Errorf("targets[%s] needs paths, file_types or exclude", id)
			}
			if len(target.Paths)+len(target.FileTypes) > 0 {
				*paths, *types = target.Paths, target.FileTypes
				if trigger != nil {
					*trigger = nil
				}
			}
			if target.Exclude != nil {
				*exclude = target.Exclude
			}
			applied[id] = true
		}
		if trigger != nil {
			if err := validateTarget(id, *trigger, nil, nil); err != nil {
				return err
			}
		}
		return validateTarget(id, *paths, *types, *exclude)
	}
	for i := range cfg.Forbidden {
		r := &cfg.Forbidden[i]
		if err := apply(r.ID, &r.Paths, &r.FileTypes, &r.Exclude, nil); err != nil {
			return err
		}
	}
	for i := range cfg.Tokens {
		r := &cfg.Tokens[i]
		if err := apply(r.ID, &r.Paths, &r.FileTypes, &r.Exclude, nil); err != nil {
			return err
		}
	}
	for i := range cfg.Layers {
		r := &cfg.Layers[i]
		if err := apply("layer:"+r.Name, &r.Paths, &r.FileTypes, &r.Exclude, nil); err != nil {
			return err
		}
	}
	for i := range cfg.Limits {
		r := &cfg.Limits[i]
		if err := apply(r.ID, &r.Paths, &r.FileTypes, &r.Exclude, nil); err != nil {
			return err
		}
	}
	for i := range cfg.Pairs {
		r := &cfg.Pairs[i]
		if err := apply(r.ID, &r.Paths, &r.FileTypes, &r.Exclude, &r.WhenChanged); err != nil {
			return err
		}
	}
	for i := range cfg.Jev.Rules {
		r := &cfg.Jev.Rules[i]
		if err := apply(r.ID, &r.Paths, &r.FileTypes, &r.Exclude, &r.WhenChanged); err != nil {
			return err
		}
	}
	for id := range overrides {
		if applied[id] {
			continue
		}
		return fmt.Errorf("targets: unknown or disabled rule %q", id)
	}
	return nil
}
