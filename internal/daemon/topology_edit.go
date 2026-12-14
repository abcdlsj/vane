package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/model"
)

func cloneVaneConfig(cfg model.VaneConfig) model.VaneConfig {
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return cfg
	}
	cloned, err := config.ParseYAML(raw)
	if err != nil {
		return cfg
	}
	return cloned
}

// EditTopologyLane adds or removes business-lane rules and runs the standard
// Validate -> Compile -> Atomic Swap pipeline (or dry-run preview with diff).
func (d *Daemon) EditTopologyLane(ctx context.Context, req model.TopologyLaneEditRequest) (model.ApplyResult, error) {
	d.mu.RLock()
	cfg := cloneVaneConfig(d.cfg)
	sceneID := d.activeScene
	d.mu.RUnlock()

	action := strings.ToLower(strings.TrimSpace(req.Action))
	laneName := strings.TrimSpace(req.Lane)
	outbound := strings.TrimSpace(req.Outbound)

	var comment string
	switch action {
	case "add":
		ruleType := strings.TrimSpace(req.RuleType)
		if ruleType == "" {
			return model.ApplyResult{}, fmt.Errorf("rule_type is required")
		}
		if outbound == "" {
			return model.ApplyResult{}, fmt.Errorf("outbound is required")
		}
		var vals []string
		for _, v := range req.Values {
			if tv := strings.TrimSpace(v); tv != "" {
				vals = append(vals, tv)
			}
		}
		if ruleType != "final" && len(vals) == 0 {
			return model.ApplyResult{}, fmt.Errorf("at least one match value is required")
		}
		if laneName == "" {
			laneName = outbound
		}
		newRule := model.RuleConfig{
			Type:     ruleType,
			Values:   vals,
			Outbound: outbound,
			Lane:     laneName,
			Comment:  strings.TrimSpace(req.Comment),
		}
		if req.SceneOnly {
			idx := -1
			for i := range cfg.Scenes {
				if cfg.Scenes[i].ID == sceneID {
					idx = i
					break
				}
			}
			if idx < 0 {
				return model.ApplyResult{}, fmt.Errorf("active scene %q not found", sceneID)
			}
			cfg.Scenes[idx].ExtraRules = append(cfg.Scenes[idx].ExtraRules, newRule)
			comment = fmt.Sprintf("Add scene lane %s -> %s", laneName, outbound)
		} else {
			// Insert before trailing final rule so the new lane actually matches traffic.
			insertAt := len(cfg.Rules)
			for i, r := range cfg.Rules {
				if r.Type == "final" {
					insertAt = i
					break
				}
			}
			cfg.Rules = slices.Insert(cfg.Rules, insertAt, newRule)
			comment = fmt.Sprintf("Add lane %s -> %s", laneName, outbound)
		}

	case "delete":
		if laneName == "" {
			return model.ApplyResult{}, fmt.Errorf("lane is required")
		}
		matchLane := func(r model.RuleConfig) bool {
			if r.Type == "final" {
				return false
			}
			effective := strings.TrimSpace(r.Lane)
			if effective == "" {
				effective = r.Outbound
			}
			if effective != laneName {
				return false
			}
			if outbound != "" && r.Outbound != outbound {
				return false
			}
			return true
		}

		removed := 0
		if req.SceneOnly {
			for i := range cfg.Scenes {
				if cfg.Scenes[i].ID != sceneID {
					continue
				}
				kept := cfg.Scenes[i].ExtraRules[:0]
				for _, r := range cfg.Scenes[i].ExtraRules {
					if matchLane(r) {
						removed++
						continue
					}
					kept = append(kept, r)
				}
				cfg.Scenes[i].ExtraRules = kept
				break
			}
		} else {
			kept := make([]model.RuleConfig, 0, len(cfg.Rules))
			for _, r := range cfg.Rules {
				if matchLane(r) {
					removed++
					continue
				}
				kept = append(kept, r)
			}
			cfg.Rules = kept
			for i := range cfg.Scenes {
				if cfg.Scenes[i].ID != sceneID {
					continue
				}
				scKept := make([]model.RuleConfig, 0, len(cfg.Scenes[i].ExtraRules))
				for _, r := range cfg.Scenes[i].ExtraRules {
					if matchLane(r) {
						removed++
						continue
					}
					scKept = append(scKept, r)
				}
				cfg.Scenes[i].ExtraRules = scKept
				break
			}
		}
		if removed == 0 {
			return model.ApplyResult{}, fmt.Errorf("no rules matched lane %q", laneName)
		}
		comment = fmt.Sprintf("Remove lane %s (%d rule(s))", laneName, removed)

	default:
		return model.ApplyResult{}, fmt.Errorf("unsupported action %q (expected add or delete)", req.Action)
	}

	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return model.ApplyResult{}, err
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		DryRun:  req.DryRun,
		Comment: comment,
	}), nil
}

// EditTopologyDetour configures or clears a node's upstream detour relay (or
// creates a new chained landing node), enforcing the DAG cycle guard and atomic
// swap semantics.
func (d *Daemon) EditTopologyDetour(ctx context.Context, req model.TopologyDetourEditRequest) (model.ApplyResult, error) {
	d.mu.RLock()
	cfg := cloneVaneConfig(d.cfg)
	sceneID := d.activeScene
	d.mu.RUnlock()

	nodeTag := strings.TrimSpace(req.NodeTag)
	detour := strings.TrimSpace(req.Detour)
	if nodeTag == "" {
		return model.ApplyResult{}, fmt.Errorf("node_tag is required")
	}

	idx := -1
	for i := range cfg.Nodes {
		if cfg.Nodes[i].Tag == nodeTag {
			idx = i
			break
		}
	}

	var comment string
	if req.Create {
		if idx >= 0 {
			return model.ApplyResult{}, fmt.Errorf("node %q already exists", nodeTag)
		}
		nodeType := strings.ToLower(strings.TrimSpace(req.NodeType))
		if nodeType == "" {
			nodeType = "socks"
		}
		server := strings.TrimSpace(req.Server)
		if server == "" || req.ServerPort <= 0 || req.ServerPort > 65535 {
			return model.ApplyResult{}, fmt.Errorf("valid server and server_port are required")
		}
		region := strings.ToUpper(strings.TrimSpace(req.Region))
		if region == "" {
			region = "US"
		}
		cfg.Nodes = append(cfg.Nodes, model.NodeConfig{
			Tag:        nodeTag,
			Type:       nodeType,
			Server:     server,
			ServerPort: req.ServerPort,
			Region:     region,
			Detour:     detour,
			Username:   strings.TrimSpace(req.Username),
			Password:   strings.TrimSpace(req.Password),
		})
		if grpTag := strings.TrimSpace(req.AddToGroup); grpTag != "" {
			for i := range cfg.Groups {
				if cfg.Groups[i].Tag == grpTag && !slices.Contains(cfg.Groups[i].Outbounds, nodeTag) {
					cfg.Groups[i].Outbounds = append(cfg.Groups[i].Outbounds, nodeTag)
					break
				}
			}
		}
		if detour != "" {
			comment = fmt.Sprintf("Add chained node %s via %s", nodeTag, detour)
		} else {
			comment = fmt.Sprintf("Add node %s", nodeTag)
		}
	} else {
		if idx < 0 {
			return model.ApplyResult{}, fmt.Errorf("node %q not found", nodeTag)
		}
		cfg.Nodes[idx].Detour = detour
		if detour != "" {
			comment = fmt.Sprintf("Set detour %s -> %s", nodeTag, detour)
		} else {
			comment = fmt.Sprintf("Clear detour on %s", nodeTag)
		}
	}

	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return model.ApplyResult{}, err
	}
	return d.ApplyConfig(ctx, model.ApplyRequest{
		YAML:    raw,
		SceneID: sceneID,
		DryRun:  req.DryRun,
		Comment: comment,
	}), nil
}
