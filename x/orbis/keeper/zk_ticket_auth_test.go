package keeper

import (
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
// actually checks now (ensureZkTicketAuthOwner). creatorDID is kept only as
// ordinary object metadata; it plays no role in that check.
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
// ACP owner -- the authority ensureZkTicketAuthOwner requires.
func registerZkTicketAuthTarget(t *testing.T, k Keeper, ctx sdk.Context, creatorAddr, policyID, resource, objectID string) {
	t.Helper()
	_, err := k.GetAcpKeeper().DirectPolicyCmd(ctx, &acptypes.MsgDirectPolicyCmd{
		Creator:  creatorAddr,
		PolicyId: policyID,
		Cmd:      acptypes.NewRegisterObjectCmd(coretypes.NewObject(resource, objectID)),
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
		RequireAcp:             true,
	})
	require.NoError(t, err)
	require.Equal(t, uint64(1), setResp.Revision)

	record := k.GetZkTicketAuth(baseCtx, objectID)
	require.NotNil(t, record)
	require.Equal(t, uint64(1), record.Revision)
	require.Equal(t, "aa", record.OwnerSecretCommitment)
	require.Equal(t, "bb", record.VerifyingKey)
	require.Equal(t, "cc", record.ProvingArtifactsDigest)
	require.True(t, record.RequireAcp)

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
	// require_acp is replaced wholesale on every update, not merged with the
	// prior record -- omitting it here turns it back off.
	require.False(t, k.GetZkTicketAuth(baseCtx, objectID).RequireAcp)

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
		RequireAcp:            true,
	})
	require.NoError(t, err)
	require.Equal(t, uint64(2), setResp.Revision)
	require.Equal(t, "ee", k.GetZkTicketAuth(baseCtx, objectID).OwnerSecretCommitment)
	require.True(t, k.GetZkTicketAuth(baseCtx, objectID).RequireAcp)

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
// in ACP (as require_acp's own secondary-identity check already demands)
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

	// The owner is unaffected: ensureZkTicketAuthOwner needs no declared
	// permission.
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

	resp, err := k.ZkTicketAuth(baseCtx, &types.QueryZkTicketAuthRequest{ObjectId: "kd-zk-2"})
	require.NoError(t, err)
	require.Nil(t, resp.ZkTicketAuth)

	_, err = k.SetZkTicketAuth(ownerCtx, &types.MsgSetZkTicketAuth{
		Creator:               ownerAddr,
		ObjectId:              "kd-zk-2",
		ExpectedRevision:      0,
		OwnerSecretCommitment: "aa",
		SuiteId:               "groth16-bls12-381-v1",
		VerifyingKey:          "bb",
	})
	require.NoError(t, err)

	resp2, err := k.ZkTicketAuth(baseCtx, &types.QueryZkTicketAuthRequest{ObjectId: "kd-zk-2"})
	require.NoError(t, err)
	require.NotNil(t, resp2.ZkTicketAuth)
	require.Equal(t, uint64(1), resp2.ZkTicketAuth.Revision)
}
