package operations

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Freeze the linked clip duration before proposal/approval, not after submission.
func matchIndexDuration(id string, params map[string]string, g generationDependencyGraph) error {
	raw := strings.TrimSpace(params["audioInstructions"])
	if !strings.HasPrefix(raw, "{") {
		return nil
	}
	var opts map[string]any
	if json.Unmarshal([]byte(raw), &opts) != nil {
		return InvalidArg("invalid_voice_controls", "配音参数不是有效 JSON")
	}
	if opts["match"] != true {
		return nil
	}
	linked := map[string]bool{}
	for to, froms := range g.incoming {
		for _, from := range froms {
			if to == id {
				linked[from] = true
			}
			if from == id {
				linked[to] = true
			}
		}
	}
	count := 0
	var seconds float64
	for key := range linked {
		n := g.nodes[key]
		if n == nil || dependencyString(n, "type") != "video" {
			continue
		}
		count++
		m := dependencyMetadata(n)
		ms, _ := strconv.ParseFloat(fmt.Sprint(m["durationMs"]), 64)
		seconds = ms / 1000
		if seconds <= 0 {
			seconds, _ = strconv.ParseFloat(fmt.Sprint(m["seconds"]), 64)
		}
	}
	if count != 1 || !(seconds >= .2 && seconds <= 600) {
		return InvalidArg("invalid_voice_duration", "请关联一个时长在 0.2–600 秒的视频片段，或改用手动目标时长")
	}
	opts["target"] = seconds
	data, err := json.Marshal(opts)
	if err == nil {
		params["audioInstructions"] = string(data)
	}
	return err
}
