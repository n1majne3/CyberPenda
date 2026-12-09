package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
)

const (
	SocketFileName      = "control-plane.sock"
	ContainerSocketPath = "/task/controlplane/control-plane.sock"
)

func HostSocketPath(root, ownerKind, ownerID string) string {
	sum := sha256.Sum256([]byte(ownerKind + "\x00" + ownerID))
	return filepath.Join(root, ownerKind+"-"+hex.EncodeToString(sum[:8]), SocketFileName)
}
