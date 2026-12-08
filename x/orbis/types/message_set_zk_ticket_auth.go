package types

import (
	"encoding/hex"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

var _ sdk.Msg = &MsgSetZkTicketAuth{}

func NewMsgSetZkTicketAuth(
	creator, objectID string,
	expectedRevision uint64,
	ownerSecretCommitment, suiteID string,
	circuitVersion uint64,
	verifyingKey, provingArtifactsDigest string,
) *MsgSetZkTicketAuth {
	return &MsgSetZkTicketAuth{
		Creator:                creator,
		ObjectId:               objectID,
		ExpectedRevision:       expectedRevision,
		OwnerSecretCommitment:  ownerSecretCommitment,
		SuiteId:                suiteID,
		CircuitVersion:         circuitVersion,
		VerifyingKey:           verifyingKey,
		ProvingArtifactsDigest: provingArtifactsDigest,
	}
}

func (msg *MsgSetZkTicketAuth) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Creator); err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid creator address (%s)", err)
	}
	if msg.ObjectId == "" {
		return errorsmod.Wrap(ErrInvalidZkTicketAuth, "missing object_id")
	}
	if msg.SuiteId == "" {
		return errorsmod.Wrap(ErrInvalidZkTicketAuth, "missing suite_id")
	}
	if _, err := hex.DecodeString(msg.OwnerSecretCommitment); err != nil || msg.OwnerSecretCommitment == "" {
		return errorsmod.Wrap(ErrInvalidZkTicketAuth, "owner_secret_commitment must be non-empty hex")
	}
	if _, err := hex.DecodeString(msg.VerifyingKey); err != nil || msg.VerifyingKey == "" {
		return errorsmod.Wrap(ErrInvalidZkTicketAuth, "verifying_key must be non-empty hex")
	}
	if msg.ProvingArtifactsDigest != "" {
		if _, err := hex.DecodeString(msg.ProvingArtifactsDigest); err != nil {
			return errorsmod.Wrap(ErrInvalidZkTicketAuth, "proving_artifacts_digest must be hex when present")
		}
	}
	return nil
}
