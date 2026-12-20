package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// ID preserves the saved ID format, including the order of optional review inputs.
func ID(request report.Request, profileDigest string) string {
	add := func(name, text string) {
		if text != "" {
			sum := sha256.Sum256([]byte(text))
			profileDigest += "+" + name + ":" + hex.EncodeToString(sum[:8])
		}
	}
	add("site", request.Site)
	add("video_base", request.VideoBase)
	add("local_rules", request.LocalRules)
	if request.CodeMode {
		add("code_mode", "v1")
	}
	if request.Verify {
		add("verify", "yes")
	}
	if len(request.Feedback) > 0 {
		data, _ := json.Marshal(request.Feedback)
		add("feedback", string(data))
	}
	add("instructions", request.Instructions)
	if len(request.Reported) > 0 {
		add("reported", strings.Join(request.Reported, "\n"))
	}
	add("guidance", request.Guidance)
	if len(request.ScopedGuidance) > 0 {
		data, _ := json.Marshal(request.ScopedGuidance)
		add("scoped", string(data))
	}
	id := request.Identity
	sum := sha256.Sum256([]byte(strings.Join([]string{id.BaseSHA, id.HeadSHA, id.WorkspaceDigest, id.DiffDigest, id.ContextDigest, profileDigest}, "\n")))
	return hex.EncodeToString(sum[:8])
}
