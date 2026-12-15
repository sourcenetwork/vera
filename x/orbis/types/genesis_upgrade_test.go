package types

import (
	"testing"

	"github.com/gogo/protobuf/proto"
	"github.com/stretchr/testify/require"
)

func TestGenesisRingUpgradeInfoRoundTrips(t *testing.T) {
	genesis := &GenesisState{
		Rings: []Ring{
			{
				Id: "ring-1",
				UpgradeInfo: UpgradeInfo{
					CurrentVersion: 1,
					XNextVersion: &UpgradeInfo_NextVersion{
						NextVersion: 2,
					},
					XActivationTime: &UpgradeInfo_ActivationTime{
						ActivationTime: 500,
					},
				},
			},
		},
	}

	encoded, err := proto.Marshal(genesis)
	require.NoError(t, err)

	var decoded GenesisState
	require.NoError(t, proto.Unmarshal(encoded, &decoded))
	require.Len(t, decoded.Rings, 1)
	require.Equal(t, uint64(1), decoded.Rings[0].UpgradeInfo.CurrentVersion)
	require.Equal(t, uint64(2), decoded.Rings[0].UpgradeInfo.GetNextVersion())
	require.Equal(t, uint64(500), decoded.Rings[0].UpgradeInfo.GetActivationTime())
}

func TestGenesisValidateRingReportingConfig(t *testing.T) {
	testCases := []struct {
		name      string
		reporting ReportingConfig
		errMatch  string
	}{
		{
			name:      "zero config accepted as use-defaults",
			reporting: ReportingConfig{},
		},
		{
			name:      "valid explicit config accepted",
			reporting: DefaultReportingConfig(),
		},
		{
			name: "invalid demerit config rejected",
			reporting: ReportingConfig{
				BackupNodeKeys: []string{"node-2"},
				KickThreshold:  1,
			},
			errMatch: "node_offline_demerits must be at least 1",
		},
		{
			name: "zero kick threshold rejected",
			reporting: ReportingConfig{
				DemeritConfig:  DefaultDemeritConfig(),
				BackupNodeKeys: []string{"node-2"},
			},
			errMatch: "kick_threshold must be at least 1",
		},
		{
			name: "duplicate backup node keys rejected",
			reporting: ReportingConfig{
				DemeritConfig:  DefaultDemeritConfig(),
				BackupNodeKeys: []string{"node-2", "node-2"},
				KickThreshold:  1,
			},
			errMatch: "duplicate backup node key",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			genesis := DefaultGenesis()
			genesis.Rings = []Ring{{Id: "ring-1", Reporting: tc.reporting}}
			err := genesis.Validate()
			if tc.errMatch == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.errMatch)
			}
		})
	}
}

func TestGenesisValidateNodeDemerits(t *testing.T) {
	knownRing := Ring{Id: "ring-1"}

	valid := DefaultGenesis()
	valid.Rings = []Ring{knownRing}
	valid.NodeDemerits = []NodeDemeritEntry{
		{
			RingId:          "ring-1",
			NodeKey:         "node-1",
			Points:          3,
			WindowStartedAt: 100,
		},
	}
	require.NoError(t, valid.Validate())

	testCases := []struct {
		name     string
		entry    NodeDemeritEntry
		errMatch string
	}{
		{
			name:     "missing ring id",
			entry:    NodeDemeritEntry{NodeKey: "node-1", Points: 1},
			errMatch: "ring_id cannot be empty",
		},
		{
			name:     "missing node key",
			entry:    NodeDemeritEntry{RingId: "ring-1", Points: 1},
			errMatch: "node_key cannot be empty",
		},
		{
			name:     "zero points",
			entry:    NodeDemeritEntry{RingId: "ring-1", NodeKey: "node-1"},
			errMatch: "points must be at least 1",
		},
		{
			name:     "unknown ring",
			entry:    NodeDemeritEntry{RingId: "ring-999", NodeKey: "node-1", Points: 1},
			errMatch: "unknown ring",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			genesis := DefaultGenesis()
			genesis.Rings = []Ring{knownRing}
			genesis.NodeDemerits = []NodeDemeritEntry{tc.entry}
			require.ErrorContains(t, genesis.Validate(), tc.errMatch)
		})
	}

	duplicate := DefaultGenesis()
	duplicate.Rings = []Ring{knownRing}
	duplicate.NodeDemerits = []NodeDemeritEntry{
		{RingId: "ring-1", NodeKey: "node-1", Points: 1},
		{RingId: "ring-1", NodeKey: "node-1", Points: 2},
	}
	require.ErrorContains(t, duplicate.Validate(), "duplicate node_demerits entry")
}

func validZkTicketAuth(objectID string) ZkTicketAuth {
	return ZkTicketAuth{
		ObjectId:              objectID,
		Revision:              1,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	}
}

func TestGenesisValidateZkTicketAuths(t *testing.T) {
	valid := DefaultGenesis()
	valid.ZkTicketAuths = []ZkTicketAuth{validZkTicketAuth("kd-1")}
	require.NoError(t, valid.Validate())

	// An absent proving_artifacts_digest is accepted; only a present,
	// non-hex one is rejected.
	withDigest := DefaultGenesis()
	record := validZkTicketAuth("kd-1")
	record.ProvingArtifactsDigest = "cc"
	withDigest.ZkTicketAuths = []ZkTicketAuth{record}
	require.NoError(t, withDigest.Validate())

	testCases := []struct {
		name     string
		mutate   func(record *ZkTicketAuth)
		errMatch string
	}{
		{
			name:     "missing object_id",
			mutate:   func(r *ZkTicketAuth) { r.ObjectId = "" },
			errMatch: "zk_ticket_auths object_id cannot be empty",
		},
		{
			name:     "zero revision",
			mutate:   func(r *ZkTicketAuth) { r.Revision = 0 },
			errMatch: "revision 0, which is never installed",
		},
		{
			name:     "missing suite_id",
			mutate:   func(r *ZkTicketAuth) { r.SuiteId = "" },
			errMatch: "missing suite_id",
		},
		{
			name:     "empty owner_secret_commitment",
			mutate:   func(r *ZkTicketAuth) { r.OwnerSecretCommitment = "" },
			errMatch: "owner_secret_commitment must be non-empty hex",
		},
		{
			name:     "non-hex owner_secret_commitment",
			mutate:   func(r *ZkTicketAuth) { r.OwnerSecretCommitment = "zz" },
			errMatch: "owner_secret_commitment must be non-empty hex",
		},
		{
			name:     "empty verifying_key",
			mutate:   func(r *ZkTicketAuth) { r.VerifyingKey = "" },
			errMatch: "verifying_key must be non-empty hex",
		},
		{
			name:     "non-hex verifying_key",
			mutate:   func(r *ZkTicketAuth) { r.VerifyingKey = "zz" },
			errMatch: "verifying_key must be non-empty hex",
		},
		{
			name:     "non-hex proving_artifacts_digest",
			mutate:   func(r *ZkTicketAuth) { r.ProvingArtifactsDigest = "zz" },
			errMatch: "proving_artifacts_digest must be hex when present",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			genesis := DefaultGenesis()
			record := validZkTicketAuth("kd-1")
			tc.mutate(&record)
			genesis.ZkTicketAuths = []ZkTicketAuth{record}
			require.ErrorContains(t, genesis.Validate(), tc.errMatch)
		})
	}

	duplicate := DefaultGenesis()
	duplicate.ZkTicketAuths = []ZkTicketAuth{validZkTicketAuth("kd-1"), validZkTicketAuth("kd-1")}
	require.ErrorContains(t, duplicate.Validate(), "duplicate zk_ticket_auths entry")
}

func TestGenesisValidateZkTicketAuthTombstones(t *testing.T) {
	valid := DefaultGenesis()
	valid.ZkTicketAuthTombstones = []ZkTicketAuthTombstoneEntry{{ObjectId: "kd-1", Revision: 2}}
	require.NoError(t, valid.Validate())

	missingObjectID := DefaultGenesis()
	missingObjectID.ZkTicketAuthTombstones = []ZkTicketAuthTombstoneEntry{{Revision: 2}}
	require.ErrorContains(t, missingObjectID.Validate(), "zk_ticket_auth_tombstones object_id cannot be empty")

	zeroRevision := DefaultGenesis()
	zeroRevision.ZkTicketAuthTombstones = []ZkTicketAuthTombstoneEntry{{ObjectId: "kd-1"}}
	require.ErrorContains(t, zeroRevision.Validate(), "revision 0, which retirement never writes")

	// A tombstone for an object_id that also has an active record is
	// contradictory state -- only InitGenesis's own PutZkTicketAuth then
	// PutZkTicketAuthTombstone ordering could even construct it, and a
	// successful SetZkTicketAuth reinstall always deletes the tombstone
	// (DeleteZkTicketAuthTombstone) before this could arise from live
	// state transitions.
	activeAndTombstoned := DefaultGenesis()
	activeAndTombstoned.ZkTicketAuths = []ZkTicketAuth{validZkTicketAuth("kd-1")}
	activeAndTombstoned.ZkTicketAuthTombstones = []ZkTicketAuthTombstoneEntry{{ObjectId: "kd-1", Revision: 2}}
	require.ErrorContains(t, activeAndTombstoned.Validate(), "has an active record; a tombstone is only for a retired one")

	duplicate := DefaultGenesis()
	duplicate.ZkTicketAuthTombstones = []ZkTicketAuthTombstoneEntry{
		{ObjectId: "kd-1", Revision: 2},
		{ObjectId: "kd-1", Revision: 3},
	}
	require.ErrorContains(t, duplicate.Validate(), "duplicate zk_ticket_auth_tombstones entry")
}
