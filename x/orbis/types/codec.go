package types

import (
	cdctypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

// RegisterInterfaces registers module messages.
func RegisterInterfaces(registry cdctypes.InterfaceRegistry) {
	registry.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateRing{},
		&MsgFinalizeRing{},
		&MsgCancelPendingRing{},
		&MsgStartRingReshareByAcp{},
		&MsgCancelRingReshareByAcp{},
		&MsgSetRingPssIntervalByAcp{},
		&MsgSetRingPreShareEndpointsByAcp{},
		&MsgScheduleRingUpgradeByAcp{},
		&MsgCancelRingUpgradeByAcp{},
		&MsgSetRingReportingByAcp{},
		&MsgAddRingTrustedAuthRelayByAcp{},
		&MsgRemoveRingTrustedAuthRelayByAcp{},
		&MsgFinalizeRingReshareByThresholdSignature{},
		&MsgSubmitReport{},
		&MsgStoreDocument{},
		&MsgStoreKeyDerivation{},
		&MsgSetZkTicketAuth{},
		&MsgRetireZkTicketAuth{},
		&MsgCreateNodeInfo{},
		&MsgUpdateNodePeerId{},
		&MsgTransferNodeController{},
		&MsgAddNodeToWhitelist{},
		&MsgRemoveNodeFromWhitelist{},
		&MsgDrainNodeKey{},
		&MsgUpdateParams{},
	)
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
