package types

import (
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

var _ sdk.Msg = &MsgRetireZkTicketAuth{}

func NewMsgRetireZkTicketAuth(creator, objectID string, expectedRevision uint64) *MsgRetireZkTicketAuth {
	return &MsgRetireZkTicketAuth{
		Creator:          creator,
		ObjectId:         objectID,
		ExpectedRevision: expectedRevision,
	}
}

func (msg *MsgRetireZkTicketAuth) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Creator); err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid creator address (%s)", err)
	}
	if msg.ObjectId == "" {
		return errorsmod.Wrap(ErrInvalidZkTicketAuth, "missing object_id")
	}
	return nil
}
