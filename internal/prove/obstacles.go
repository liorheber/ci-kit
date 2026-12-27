package prove

// Both runtime responses are untrusted. Only expose a more specific stage
// when the two sides agree on a known category. Never forward the value.
func probeObstacle(before, after Outcome) string {
	if supported(before) != supported(after) {
		return "asymmetric_unsupported"
	}
	b, bok := before.Value.(string)
	a, aok := after.Value.(string)
	if before.Kind == "unsupported" && after.Kind == "unsupported" && bok && aok && b == a {
		switch b {
		case "go_receiver", "go_argument", "go_snapshot", "go_result":
			return b
		case "go_stream_pending", "go_stream_limit", "go_stream_timeout", "go_stream_unsupported":
			return "go_stream"
		}
	}
	return "unsupported"
}

func (run *comparison) blocked(c *Coverage, t Target, in Input, status string) {
	c.obstacle(status)
	if run.options.Agent == "fx" {
		run.feedback(t, in, status, Outcome{}, Outcome{})
	}
}

func (c *Coverage) obstacle(status string) {
	if c.Obstacles == nil {
		c.Obstacles = make(map[string]int)
	}
	c.Obstacles[status]++
}
