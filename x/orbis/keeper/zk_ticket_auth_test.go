package keeper

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	appparams "github.com/sourcenetwork/vera/app/params"
	"github.com/sourcenetwork/vera/x/orbis/types"
)

const (
	zkTicketAuthTestOwnerDID = "did:test:zk-ticket-auth-owner"
	zkTicketAuthTestOtherDID = "did:test:zk-ticket-auth-other"
)

// seedKeyDerivationOwnedBy writes a KeyDerivation directly into the store
// (bypassing StoreKeyDerivation's ring-finalization checks, which are
// irrelevant to zk_ticket_auth's own authorization logic) with creatorDID as
// its owner.
func seedKeyDerivationOwnedBy(t *testing.T, k Keeper, ctx sdk.Context, id, creatorDID string) {
	t.Helper()
	k.SetKeyDerivation(ctx, types.KeyDerivation{
		Id:         id,
		CreatorDid: creatorDID,
		RingId:     "ring-unused",
		Derivation: "m/0/1",
		PolicyId:   "policy",
		Resource:   "resource",
		Permission: "derive",
	})
}

func TestMsgServer_SetAndRetireZkTicketAuth(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	otherCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOtherDID)

	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)
	otherAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	const objectID = "kd-zk-1"
	seedKeyDerivationOwnedBy(t, k, baseCtx, objectID, zkTicketAuthTestOwnerDID)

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
}

func TestKeeper_ZkTicketAuthQuery_UnsetIsNotAnError(t *testing.T) {
	k, authKeeper, baseCtx := setupOrbisKeeper(t)
	ownerCtx := baseCtx.WithValue(appparams.ExtractedDIDContextKey, zkTicketAuthTestOwnerDID)
	ownerAddr, _ := testAccountWithPubKey(t, baseCtx, authKeeper)

	seedKeyDerivationOwnedBy(t, k, baseCtx, "kd-zk-2", zkTicketAuthTestOwnerDID)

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
