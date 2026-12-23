package keeper

import (
	"math"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	coretypes "github.com/sourcenetwork/acp_core/pkg/types"
	"github.com/stretchr/testify/require"

	appparams "github.com/sourcenetwork/vera/app/params"
	acptypes "github.com/sourcenetwork/vera/x/acp/types"
	"github.com/sourcenetwork/vera/x/orbis/types"
)

const (
	zkTicketAuthTestOwnerDID = "did:test:zk-ticket-auth-owner"
	zkTicketAuthTestOtherDID = "did:test:zk-ticket-auth-other"
)

const testZkTicketAuthPolicy = `
name: zk ticket auth test policy
resources:
- name: resource
  permissions:
  - name: update_zk_ticket_auth
    expr: zk_ticket_auth_updater
  relations:
  - name: zk_ticket_auth_updater
    types:
    - actor
`

// testZkTicketAuthPolicyNoPermission mirrors testNonRingPolicy -- a
// minimal policy that registers objects in ACP but declares no
// permissions or relations at all on its resource, so
// update_zk_ticket_auth is simply unavailable to delegate.
const testZkTicketAuthPolicyNoPermission = `
name: zk ticket auth test policy without delegation
resources:
- name: resource
`

// seedKeyDerivationOwnedBy writes a KeyDerivation directly into the store
// (bypassing StoreKeyDerivation's ring-finalization checks, which are
// irrelevant to zk_ticket_auth's own authorization logic), filed under
// policyID/"resource" -- the ACP identity zk_ticket_auth administration
// actually checks now (ensureZkTicketAuthAuthorized). creatorDID is kept
// only as ordinary object metadata; it plays no role in that check.
func seedKeyDerivationOwnedBy(t *testing.T, k Keeper, ctx sdk.Context, id, policyID, creatorDID string) {
	t.Helper()
	k.SetKeyDerivation(ctx, types.KeyDerivation{
		Id:         id,
		CreatorDid: creatorDID,
		RingId:     "ring-unused",
		Derivation: "m/0/1",
		PolicyId:   policyID,
		Resource:   "resource",
		Permission: "derive",
	})
}

// registerZkTicketAuthTarget registers (policyID, resource, objectID) as an
// ACP object, making whichever actor `ctx` resolves to (via ctxWithDID) its
// ACP owner -- the authority ensureZkTicketAuthAuthorized's owner path
// requires.
func registerZkTicketAuthTarget(t *testing.T, k Keeper, ctx sdk.Context, creatorAddr, policyID, resource, objectID string) {
	t.Helper()
	_, err := k.GetAcpKeeper().DirectPolicyCmd(ctx, &acptypes.MsgDirectPolicyCmd{
		Creator:  creatorAddr,
		PolicyId: policyID,
		Cmd:      acptypes.NewRegisterObjectCmd(coretypes.NewObject(resource, objectID)),
	})
	require.NoError(t, err)
}

// archiveZkTicketAuthTarget archives an already-registered (policyID,
// resource, objectID) ACP object -- ensureZkTicketAuthAuthorized must
// reject both its owner and any update_zk_ticket_auth delegate once this
// has run, see TestMsgServer_EnsureZkTicketAuthAuthorized_RejectsArchivedObject.
func archiveZkTicketAuthTarget(t *testing.T, k Keeper, ctx sdk.Context, creatorAddr, policyID, resource, objectID string) {
	t.Helper()
	_, err := k.GetAcpKeeper().DirectPolicyCmd(ctx, &acptypes.MsgDirectPolicyCmd{
		Creator:  creatorAddr,
		PolicyId: policyID,
		Cmd:      acptypes.NewArchiveObjectCmd(coretypes.NewObject(resource, objectID)),
	})
	require.NoError(t, err)
}

// grantZkTicketAuthUpdater grants actorDID the zk_ticket_auth_updater
// relation on (resource, objectID) under policyID -- the policy-native
// delegation ensureZkTicketAuthAuthorized checks via
// ACPPermissionUpdateZkTicketAuth, in place of any bespoke field. Requires
// the ctx/creatorAddr pair to already be the object's registered ACP owner
// (SetRelationshipCmd's own authority check).
func grantZkTicketAuthUpdater(t *testing.T, k Keeper, ctx sdk.Context, creatorAddr, policyID, resource, objectID, actorDID string) {
	t.Helper()
	_, err := k.GetAcpKeeper().DirectPolicyCmd(ctx, &acptypes.MsgDirectPolicyCmd{
		Creator:  creatorAddr,
		PolicyId: policyID,
		Cmd: acptypes.NewSetRelationshipCmd(coretypes.NewActorRelationship(
			resource, objectID, "zk_ticket_auth_updater", actorDID,
		)),
	})
	require.NoError(t, err)
}

func TestMsgServer_SetAndRetireZkTicketAuth(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	otherCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOtherDID)

	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	otherAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)

	const objectID = "kd-zk-1"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// Target doesn't exist yet -> ErrZkTicketAuthTargetNotFound.
	_, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              "no-such-object",
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthTargetNotFound)

	// A non-owner cannot install a record for someone else's object.
	_, err = k.SetZkTicketAuth(otherCtx, &types.MsgSetZkTicketAuth{
		Creator:               otherAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))

	// Wrong expected_revision on first install is rejected.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)

	// Owner installs the record for the first time.
	setResp, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:                ownerAddr,
		ObjectId:               objectID,
		ExpectedRevision:       0,
		OwnerSecretCommitment:  "aa",
		SuiteId:                "groth16-bls12-381-v1",
		CircuitVersion:         1,
		VerifyingKey:           "bb",
		ProvingArtifactsDigest: "cc",
		RequireTicketAndAcp:    true,
	})
	require.NoError(t, err)
	require.Equal(t, uint64(1), setResp.Revision)

	record := k.GetZkTicketAuth(baseCtx, objectID)
	require.NotNil(t, record)
	require.Equal(t, uint64(1), record.Revision)
	require.Equal(t, "aa", record.OwnerSecretCommitment)
	require.Equal(t, "bb", record.VerifyingKey)
	require.Equal(t, "cc", record.ProvingArtifactsDigest)
	require.True(t, record.RequireTicketAndAcp)

	// A stale expected_revision on update is rejected, and leaves the
	// record untouched.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "dd",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)
	require.Equal(t, "aa", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)

	// A correctly-sequenced update bumps the revision.
	setResp2, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "dd",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)
	require.Equal(t, uint64(2), setResp2.Revision)
	require.Equal(t, "dd", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)
	// require_ticket_and_acp is replaced wholesale on every update, not merged with the
	// prior record -- omitting it here turns it back off.
	require.False(t, k.GetZkTicketAuth(baseCtx, objectID).RequireTicketAndAcp)

	// A non-owner cannot retire it either.
	_, err = k.RetireZkTicketAuth(otherCtx, &types.MsgRetireZkTicketAuth{
		Creator:          otherAddr,
		ObjectId:         objectID,
		ExpectedRevision: 2,
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)
	require.NotNil(t, k.GetZkTicketAuth(baseCtx, objectID))

	// Wrong expected_revision on retire is rejected.
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 1,
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)

	// Owner retires it.
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 2,
	})
	require.NoError(t, err)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))

	// Retiring again (already gone) is ErrZkTicketAuthNotFound.
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 0,
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthNotFound)

	// An object that exists on the orbis chain but was never registered as
	// an ACP object has no owner, so zk_ticket_auth can never be
	// installed on it -- not even by whoever created it on-chain.
	const unregisteredID = "kd-zk-unregistered"
	seedKeyDerivationOwnedBy(t, k, baseCtx, unregisteredID, policyID, zkTicketAuthTestOwnerDID)
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              unregisteredID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)
}

func TestMsgServer_SetZkTicketAuth_PolicyDelegatedUpdater(t *testing.T) {
	const delegateDID = "did:test:zk-ticket-auth-delegate"

	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	delegateCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, delegateDID)
	otherCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOtherDID)

	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	delegateAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	otherAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)
	const objectID = "kd-zk-delegate"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// Before any delegation is granted, a non-owner is rejected.
	_, err := k.SetZkTicketAuth(delegateCtx, &types.MsgSetZkTicketAuth{
		Creator:               delegateAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)

	// Owner installs the record.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)

	// Owner delegates update_zk_ticket_auth on the object to a different
	// actor, purely through the policy's own relation graph -- no
	// orbis-chain field involved.
	grantZkTicketAuthUpdater(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID, delegateDID)

	// The delegate can now update it.
	setResp, err := k.SetZkTicketAuth(delegateCtx, &types.MsgSetZkTicketAuth{
		Creator:               delegateAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "ee",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
		RequireTicketAndAcp:   true,
	})
	require.NoError(t, err)
	require.Equal(t, uint64(2), setResp.Revision)
	require.Equal(t, "ee", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)
	require.True(t, k.GetZkTicketAuth(baseCtx, objectID).RequireTicketAndAcp)

	// A third actor, with no relation on the object at all, is still
	// rejected.
	_, err = k.SetZkTicketAuth(otherCtx, &types.MsgSetZkTicketAuth{
		Creator:               otherAddr,
		ObjectId:              objectID,
		ExpectedRevision:      2,
		OwnerSecretCommitment: "ff",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)

	// The delegate can retire it too, without being the object's owner.
	_, err = k.RetireZkTicketAuth(delegateCtx, &types.MsgRetireZkTicketAuth{
		Creator:          delegateAddr,
		ObjectId:         objectID,
		ExpectedRevision: 2,
	})
	require.NoError(t, err)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))
}

// TestMsgServer_SetZkTicketAuth_UndeclaredPermissionHasNoDelegation uses
// testZkTicketAuthPolicyNoPermission, a policy that registers its objects
// in ACP (as require_ticket_and_acp's own secondary-identity check already demands)
// but never declares update_zk_ticket_auth on its resource type at all --
// confirming that
// ensureZkTicketAuthAuthorized still lets the owner through (no schema
// change required for that), while a non-owner is rejected outright rather
// than surfacing ACP's internal "permission not found" error.
func TestMsgServer_SetZkTicketAuth_UndeclaredPermissionHasNoDelegation(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	otherCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOtherDID)

	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	otherAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicyNoPermission)
	const objectID = "kd-zk-no-permission"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// The owner is unaffected: ensureZkTicketAuthAuthorized's owner-ACP
	// check needs no declared permission.
	_, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)

	// A non-owner has no way to be authorized on a policy that never
	// declared update_zk_ticket_auth -- a clean ErrUnauthorizedZkTicketAuthUpdate,
	// not a leaked ACP "permission not found" error.
	_, err = k.SetZkTicketAuth(otherCtx, &types.MsgSetZkTicketAuth{
		Creator:               otherAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "bb",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)
}

func TestKeeper_ZkTicketAuthQuery_UnsetIsNotAnError(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)
	seedKeyDerivationOwnedBy(t, k, baseCtx, "kd-zk-2", policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", "kd-zk-2")

	// Unset: NextExpectedRevision is 0, the value a first-time install must
	// present.
	resp, err := k.ZkTicketAuth(baseCtx, &types.QueryZkTicketAuthRequest{ObjectId: "kd-zk-2"})
	require.NoError(t, err)
	require.Nil(t, resp.ZkTicketAuth)
	require.Equal(t, uint64(0), resp.NextExpectedRevision)

	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              "kd-zk-2",
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)

	// Installed: NextExpectedRevision tracks the record's own revision,
	// same as ZkTicketAuth.Revision.
	resp2, err := k.ZkTicketAuth(baseCtx, &types.QueryZkTicketAuthRequest{ObjectId: "kd-zk-2"})
	require.NoError(t, err)
	require.NotNil(t, resp2.ZkTicketAuth)
	require.Equal(t, uint64(1), resp2.ZkTicketAuth.Revision)
	require.Equal(t, uint64(1), resp2.NextExpectedRevision)

	// Retired: ZkTicketAuth goes back to unset, but NextExpectedRevision
	// still tells a caller what a reinstall must present -- it is not 0
	// again, and not the retired record's own revision (1) either.
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         "kd-zk-2",
		ExpectedRevision: 1,
	})
	require.NoError(t, err)
	resp3, err := k.ZkTicketAuth(baseCtx, &types.QueryZkTicketAuthRequest{ObjectId: "kd-zk-2"})
	require.NoError(t, err)
	require.Nil(t, resp3.ZkTicketAuth)
	require.Equal(t, uint64(2), resp3.NextExpectedRevision)
}

// TestMsgServer_ZkTicketAuth_ReinstallAfterRetirementContinuesRevision
// covers both MsgSetZkTicketAuth and MsgRetireZkTicketAuth across a
// retire-then-reinstall cycle: RetireZkTicketAuth used to delete the only
// trace of a record's revision, so a reinstalled record restarted at
// revision 1 -- letting a stale request prepared against the
// pre-retirement state (expected_revision: 0, as a first-time install
// would use) silently apply to the unrelated replacement record. See
// PutZkTicketAuthTombstone/GetZkTicketAuthRevision.
func TestMsgServer_ZkTicketAuth_ReinstallAfterRetirementContinuesRevision(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)
	const objectID = "kd-zk-reinstall"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// Install, then retire at revision 1. Retirement's tombstone burns one
	// past that revision (2), not revision 1 itself -- see
	// PutZkTicketAuthTombstone's doc comment for why.
	_, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 1,
	})
	require.NoError(t, err)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))
	require.Equal(t, uint64(2), k.GetZkTicketAuthRevision(baseCtx, objectID))

	// A stale reinstall prepared against the pre-retirement state (as a
	// first-time install would use) must not silently apply to the
	// replacement record.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "11",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))

	// Nor must a set signed against exactly the revision retirement itself
	// read (1) -- as a request prepared and held back right before
	// retirement would be. That exact revision is the one retirement's
	// tombstone deliberately burns, precisely so a delayed request like
	// this one can never reinstall the retired authorization.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "ff",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))

	// Only the value GetZkTicketAuthRevision now actually reads (one past
	// the retired revision) reinstalls it, continuing the counter past
	// both the pre-retirement revision and retirement's own burned slot.
	setResp, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      2,
		OwnerSecretCommitment: "22",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)
	require.Equal(t, uint64(3), setResp.Revision)
	require.Equal(t, "22", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)

	// The reinstall also cleared the now-obsolete tombstone: genesis
	// export must not carry a tombstone alongside an active record for the
	// same object_id (GenesisState.Validate rejects exactly that
	// combination), and GetAllZkTicketAuthTombstones is what ExportGenesis
	// reads from.
	require.Empty(t, k.GetAllZkTicketAuthTombstones(baseCtx))

	// Retiring the reinstalled record against the old, pre-retirement
	// revision fails; against its own current revision it succeeds, and
	// the tombstone continues to track one past the latest revision
	// reached.
	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 2,
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionMismatch)

	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: 3,
	})
	require.NoError(t, err)
	require.Nil(t, k.GetZkTicketAuth(baseCtx, objectID))
	require.Equal(t, uint64(4), k.GetZkTicketAuthRevision(baseCtx, objectID))
}

// TestMsgServer_EnsureZkTicketAuthAuthorized_RejectsArchivedObject confirms
// an archived object is rejected outright, for both its former owner and a
// policy-granted update_zk_ticket_auth delegate, rather than falling
// through to VerifyAccessRequest's permission-graph check -- which has no
// notion of ACP object registration or archival at all, and so would
// otherwise let a still-granted delegate bypass archival entirely.
func TestMsgServer_EnsureZkTicketAuthAuthorized_RejectsArchivedObject(t *testing.T) {
	const delegateDID = "did:test:zk-ticket-auth-archived-delegate"

	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	delegateCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, delegateDID)
	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	delegateAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)
	const objectID = "kd-zk-archived"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)
	grantZkTicketAuthUpdater(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID, delegateDID)

	_, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)

	archiveZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// The owner is rejected now that the object is archived.
	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "bb",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)

	// So is the delegate, despite still holding update_zk_ticket_auth on
	// the policy's own relation graph -- the permission fallback is never
	// reached for an archived object.
	_, err = k.SetZkTicketAuth(delegateCtx, &types.MsgSetZkTicketAuth{
		Creator:               delegateAddr,
		ObjectId:              objectID,
		ExpectedRevision:      1,
		OwnerSecretCommitment: "cc",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrUnauthorizedZkTicketAuthUpdate)
	require.Equal(t, "aa", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)
}

// TestMsgServer_ZkTicketAuth_RejectsExhaustedRevisionBeforeMutatingState
// confirms SetZkTicketAuth/RetireZkTicketAuth reject a revision counter
// already at math.MaxUint64 up front, rather than silently wrapping to 0
// on the +1 -- which would be indistinguishable from "never installed" and
// let a stale compare-and-swap succeed again. An ordinary, far smaller
// increment (1 to 2, exercised throughout the other tests in this file)
// is unaffected.
func TestMsgServer_ZkTicketAuth_RejectsExhaustedRevisionBeforeMutatingState(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	policyID := createACPPolicy(t, k, ownerCtx, ownerAddr, testZkTicketAuthPolicy)
	const objectID = "kd-zk-exhausted"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, policyID, zkTicketAuthTestOwnerDID)
	registerZkTicketAuthTarget(t, k, ownerCtx, ownerAddr, policyID, "resource", objectID)

	// Directly seeds the exhausted state -- reaching it through 2^64
	// ordinary increments isn't something a test can do.
	k.PutZkTicketAuth(baseCtx, types.ZkTicketAuth{
		ObjectId:              objectID,
		Revision:              math.MaxUint64,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})

	_, err := k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              objectID,
		ExpectedRevision:      math.MaxUint64,
		OwnerSecretCommitment: "cc",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionExhausted)
	require.Equal(t, uint64(math.MaxUint64), k.GetZkTicketAuth(baseCtx, objectID).Revision)

	_, err = k.RetireZkTicketAuth(ownerCtx, &types.MsgRetireZkTicketAuth{
		Creator:          ownerAddr,
		ObjectId:         objectID,
		ExpectedRevision: math.MaxUint64,
	})
	require.ErrorIs(t, err, types.ErrZkTicketAuthRevisionExhausted)
	require.NotNil(t, k.GetZkTicketAuth(baseCtx, objectID))
}
