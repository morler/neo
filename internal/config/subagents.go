package config

import (
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// UnmarshalYAML distinguishes omitted limits from invalid explicit zeroes.
func (b *Backend) UnmarshalYAML(node *yaml.Node) error {
	var fields struct {
		Provider  string
		Model     string
		MaxAgents yaml.Node `yaml:"max_agents"`
		MaxWall   yaml.Node `yaml:"max_wall"`
	}
	if err := node.Decode(&fields); err != nil {
		return err
	}
	next := Backend{Provider: fields.Provider, Model: fields.Model}
	if n := fields.MaxAgents; n.Kind != 0 {
		if n.ShortTag() != "!!int" || n.Decode(&next.MaxAgents) != nil || next.MaxAgents <= 0 {
			return fmt.Errorf("subagents.max_agents must be a positive integer")
		}
	}
	if n := fields.MaxWall; n.Kind != 0 {
		wall, err := time.ParseDuration(n.Value)
		if n.ShortTag() != "!!str" || err != nil || wall <= 0 {
			return fmt.Errorf("subagents.max_wall must be a positive duration (for example, 15m)")
		}
		next.MaxWall = wall
	}
	*b = next
	return nil
}
