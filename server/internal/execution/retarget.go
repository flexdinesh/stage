package execution

import (
	"fmt"
	"slices"
)

// Effort is the effort a config for model may set: the first option a
// config for it may set (harness-wide, then the model's own) that is a
// choice with no dependency. It is found by declaration only, never by
// harness or option id; ok is false when the model declares none. An
// unlisted model reads as the harness default.
func (f Capabilities) Effort(model string) (Option, bool) {
	for _, o := range f.OptionsFor(f.model(model)) {
		if o.EffectiveKind() == OptionChoice && o.DependsOn == nil {
			return o, true
		}
	}
	return Option{}, false
}

// EffortValue is the effort c sets under model: the string value of
// model's effort option, "" for the harness default or when the model
// declares none.
func (f Capabilities) EffortValue(c Config, model string) string {
	o, ok := f.Effort(model)
	if !ok {
		return ""
	}
	if v, set := c.Lookup(o.ID); set && !v.IsBool {
		return v.Str
	}
	return ""
}

func (f Capabilities) model(id string) *Model {
	if id == "" {
		return nil
	}
	i := slices.IndexFunc(f.Models, func(m Model) bool { return m.ID == id })
	if i < 0 {
		return nil
	}
	return &f.Models[i]
}

// FitError is why a config does not fit capabilities: Field is "model" or
// "effort", Reason says why in words a person reads.
type FitError struct {
	Field  string
	Reason string
}

func (e *FitError) Error() string { return e.Reason }

// FitConfig moves config c onto f with model and effort set: model must be
// one f offers ("" is the harness default) and a non-empty effort a value
// of model's effort option (Effort), else a *FitError. explicit: effort
// was asked for, so a model with no effort refuses a non-empty one rather
// than dropping it. c's options with id dropEffort (the effort option c was
// saved under) and model's effort option are replaced by effort ("" leaves
// it out). Every other option, the permission and the mode stay only while
// f takes them (declared, a value it takes, its dependency met); the rest
// are dropped or cleared. Other errors are malformed capabilities.
func (f Capabilities) FitConfig(c Config, model, effort string, explicit bool, dropEffort string) (Config, error) {
	if err := f.Valid(); err != nil {
		return Config{}, err
	}
	m := f.model(model)
	if model != "" {
		if m == nil {
			return Config{}, &FitError{Field: "model", Reason: fmt.Sprintf("model %s is not offered", model)}
		}
		if err := RequireAvailable("model "+m.ID, m.Availability); err != nil {
			return Config{}, &FitError{Field: "model", Reason: err.Error()}
		}
	}
	declared := f.OptionsFor(m)
	eff, hasEffort := f.Effort(model)
	switch {
	case !hasEffort && effort != "" && explicit:
		return Config{}, &FitError{Field: "effort", Reason: fmt.Sprintf("%s declares no effort", modelName(m))}
	case !hasEffort:
		effort = ""
	case effort != "" && eff.check(StringValue(effort)) != nil:
		return Config{}, &FitError{Field: "effort", Reason: fmt.Sprintf("%s does not take %s %s", modelName(m), eff.Title(), effort)}
	}
	out := Config{Model: model, Options: []ModelOption{}}
	for _, v := range c.Options {
		if v.ID == dropEffort || hasEffort && v.ID == eff.ID {
			continue
		}
		i := slices.IndexFunc(declared, func(o Option) bool { return o.ID == v.ID })
		if i >= 0 && declared[i].check(v.Value) == nil && !slices.ContainsFunc(out.Options, func(k ModelOption) bool { return k.ID == v.ID }) {
			out.Options = append(out.Options, v)
		}
	}
	if hasEffort && effort != "" {
		out.Options = append(out.Options, ModelOption{ID: eff.ID, Value: StringValue(effort)})
	}
	out.Options = keepDependencies(out.Options, declared)
	if RequireChoice("permission", c.Permission, f.permissions(m)) == nil {
		out.Permission = c.Permission
	}
	if RequireChoice("interaction mode", c.Mode, f.Modes) == nil {
		out.Mode = c.Mode
	}
	if err := f.ValidateConfig(out); err != nil {
		return Config{}, err
	}
	return out, nil
}

func (f Capabilities) permissions(m *Model) []Choice {
	if m == nil {
		return f.Permissions
	}
	return f.PermissionsFor(*m)
}

// keepDependencies drops options whose dependency is not met (its selected
// value, else its default), until every kept one's is.
func keepDependencies(options []ModelOption, declared []Option) []ModelOption {
	for {
		i := slices.IndexFunc(options, func(v ModelOption) bool {
			o := declared[slices.IndexFunc(declared, func(o Option) bool { return o.ID == v.ID })]
			if o.DependsOn == nil {
				return false
			}
			j := slices.IndexFunc(declared, func(d Option) bool { return d.ID == o.DependsOn.Option })
			got, ok := declared[j].Value(Config{Options: options})
			return !ok || got != o.DependsOn.Value
		})
		if i < 0 {
			return options
		}
		options = slices.Delete(options, i, i+1)
	}
}

func modelName(m *Model) string {
	if m == nil {
		return "the harness default model"
	}
	if m.Label != "" {
		return m.Label
	}
	return m.ID
}
