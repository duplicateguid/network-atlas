package rules

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"udit.ca/network-atlas/internal/model"
)

//go:embed rules.yaml
var embedded []byte

// table is the content of rules.yaml, which describes the format.
type table struct {
	Devices  []deviceRule `yaml:"devices"`
	Services []labelRule  `yaml:"services"`
}

type deviceRule struct {
	ID               string            `yaml:"id"`
	When             []deviceCondition `yaml:"when"`
	Unless           []deviceCondition `yaml:"unless"`
	Type             model.DeviceType  `yaml:"type"`
	Name             string            `yaml:"name"`
	NameFromInstance bool              `yaml:"name_from_instance"`
}

type labelRule struct {
	Label string             `yaml:"label"`
	When  []serviceCondition `yaml:"when"`
}

type deviceCondition struct {
	Name             []pattern `yaml:"name"`
	Vendor           []pattern `yaml:"vendor"`
	Model            []pattern `yaml:"model"`
	UPnP             []pattern `yaml:"upnp"`
	Banner           []pattern `yaml:"banner"`
	Gateway          bool      `yaml:"gateway"`
	ThisMachine      bool      `yaml:"this_machine"`
	serviceCondition `yaml:",inline"`
}

type serviceCondition struct {
	Service  []pattern `yaml:"service"`
	Instance []pattern `yaml:"instance"`
	Port     []int     `yaml:"port"`
}

// pattern is a text in which "*" stands for any text.
type pattern struct{ expression *regexp.Regexp }

// UnmarshalYAML implements yaml.Unmarshaler.
func (p *pattern) UnmarshalYAML(node *yaml.Node) error {
	var text string
	if err := node.Decode(&text); err != nil {
		return err
	}
	parts := strings.Split(text, "*")
	for index := range parts {
		parts[index] = regexp.QuoteMeta(parts[index])
	}
	expression, err := regexp.Compile("(?is)^" + strings.Join(parts, ".*") + "$")
	p.expression = expression
	return err
}

// load reads a table and refuses one with a rule that could never apply, always
// applies, or gives nothing.
func load(data []byte) (table, error) {
	var result table
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&result); err != nil {
		return table{}, fmt.Errorf("read rules: %w", err)
	}
	for index, rule := range result.Devices {
		if err := rule.check(); err != nil {
			return table{}, fmt.Errorf("device rule %d (%q): %w", index+1, rule.ID, err)
		}
	}
	for index, rule := range result.Services {
		if err := rule.check(); err != nil {
			return table{}, fmt.Errorf("service rule %d (%q): %w", index+1, rule.Label, err)
		}
	}
	return result, nil
}

var (
	errUnnamed   = errors.New("it has no id")
	errNoOutcome = errors.New("it gives nothing")
	errTwoNames  = errors.New("it gives a name in two ways")
	errNoWhen    = errors.New("it has no condition")
	errEmpty     = errors.New("a condition is empty")
)

func (r deviceRule) check() error {
	switch {
	case r.ID == "":
		return errUnnamed
	case r.Type == "" && r.Name == "" && !r.NameFromInstance:
		return errNoOutcome
	case r.Name != "" && r.NameFromInstance:
		return errTwoNames
	case len(r.When) == 0:
		return errNoWhen
	}
	for _, conditions := range [][]deviceCondition{r.When, r.Unless} {
		for _, condition := range conditions {
			if condition.empty() {
				return errEmpty
			}
		}
	}
	return nil
}

func (r labelRule) check() error {
	switch {
	case r.Label == "":
		return errNoOutcome
	case len(r.When) == 0:
		return errNoWhen
	}
	for _, condition := range r.When {
		if condition.empty() {
			return errEmpty
		}
	}
	return nil
}

func (c deviceCondition) empty() bool {
	texts := len(c.Name) + len(c.Vendor) + len(c.Model) + len(c.UPnP) + len(c.Banner)
	return texts == 0 && !c.Gateway && !c.ThisMachine && c.serviceCondition.empty()
}

func (c serviceCondition) empty() bool {
	return len(c.Service)+len(c.Instance)+len(c.Port) == 0
}
