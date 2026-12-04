package fs

import "time"

type FSLayer struct {
	LayerID          string            `json:"layer_id"`
	Name             string            `json:"name"`
	BaseRootPath     string            `json:"base_root_path"`
	ParentLayerID    string            `json:"parent_layer_id"`
	ActorID          string            `json:"actor_id"`
	State            string            `json:"state"`
	SnapGen          int64             `json:"snap_gen"`
	Fence            int64             `json:"fence"`
	ExclusiveMountID string            `json:"exclusive_mount_id"`
	MountLeaseUntil  *time.Time        `json:"mount_lease_until"`
	MountLeaseTTLMS  int64             `json:"mount_lease_ttl_ms"`
	MountExpired     bool              `json:"mount_expired"`
	Tags             map[string]string `json:"tags,omitempty"`
	ExpiresAt        *time.Time        `json:"expires_at"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}
