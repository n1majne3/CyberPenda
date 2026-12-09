package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

const (
	SocketFileName      = "control-plane.sock"
	ContainerSocketPath = "/task/control-plane.sock"
)

func HostSocketPath(ownerKind, ownerID string) string {
	sum := sha256.Sum256([]byte(ownerKind + "\x00" + ownerID))
	name := ownerKind + "-" + hex.EncodeToString(sum[:12]) + ".sock"
	return filepath.Join(os.TempDir(), "cyberpenda-controlplane", name)
}
