package runtime

import (
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"pentest/internal/adapters"
	"pentest/internal/task"
)

var imageSHA256 = regexp.MustCompile("^[a-f0-9]{64}$")
var imagePlatform = regexp.MustCompile("^[a-z0-9_-]+/[a-z0-9_-]+$")

func inspectSandboxImage(ctx context.Context, cli, containerID string) task.EventPayload {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, cli, "container", "inspect", "--format", "{{.Config.Image}}|{{.Image}}", containerID).Output()
	if err != nil {
		return nil
	}
	reference, id, ok := strings.Cut(strings.TrimSpace(string(out)), "|")
	hash := strings.TrimPrefix(id, "sha256:")
	if !ok || reference == "" || !imageSHA256.MatchString(hash) {
		return nil
	}
	payload := task.EventPayload{
		"phase": "image_resolved", "container_id": containerID,
		"image": reference, "image_id_sha256": hash,
	}
	repository, pinned, _ := strings.Cut(reference, "@")
	if hash, ok := strings.CutPrefix(pinned, "sha256:"); ok && imageSHA256.MatchString(hash) {
		payload["image"] = repository
		payload["image_digest_sha256"] = hash
	}
	out, err = exec.CommandContext(ctx, cli, "image", "inspect", "--format", "{{json .RepoDigests}}|{{.Os}}/{{.Architecture}}", id).Output()
	if err != nil {
		return payload
	}
	raw, platform, ok := strings.Cut(strings.TrimSpace(string(out)), "|")
	if ok && imagePlatform.MatchString(platform) {
		payload["platform"] = platform
	}
	var digests []string
	if pinned != "" || json.Unmarshal([]byte(raw), &digests) != nil {
		return payload
	}
	if colon := strings.LastIndex(repository, ":"); colon > strings.LastIndex(repository, "/") {
		repository = repository[:colon]
	}
	for _, digest := range digests {
		name, value, ok := strings.Cut(digest, "@sha256:")
		if ok && name == repository && imageSHA256.MatchString(value) {
			payload["image_digest_sha256"] = value
			break
		}
	}
	return payload
}

func (d DockerCLISandboxBridgeDocker) SandboxImageEvent(ctx context.Context, containerID string) task.EventPayload {
	identity := inspectSandboxImage(ctx, d.cli(), containerID)
	return adapters.NewRedactor(EnvSecretValues(d.CreateEnv)).Redact(identity)
}
