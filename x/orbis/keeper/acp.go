package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"
	coretypes "github.com/sourcenetwork/acp_core/pkg/types"

	acptypes "github.com/sourcenetwork/vera/x/acp/types"
	"github.com/sourcenetwork/vera/x/orbis/types"
)

func (k *Keeper) registerRingACPObject(goCtx context.Context, creator string, policyID string, ringID string) error {
	_, err := k.GetAcpKeeper().DirectPolicyCmd(goCtx, &acptypes.MsgDirectPolicyCmd{
		Creator:  creator,
		PolicyId: policyID,
		Cmd:      acptypes.NewRegisterObjectCmd(coretypes.NewObject(types.ACPResourceRing, ringID)),
	})
	return err
}

func (k *Keeper) ensureRingCreatePermission(goCtx context.Context, policyID string, creatorDID string) error {
	if policyID == "" {
		return errorsmod.Wrap(types.ErrInvalidRing, "missing policy_id")
	}

	resp, err := k.GetAcpKeeper().VerifyAccessRequest(goCtx, &acptypes.QueryVerifyAccessRequestRequest{
		PolicyId: policyID,
		AccessRequest: &coretypes.AccessRequest{
			Operations: []*coretypes.Operation{
				{
					Object:     coretypes.NewObject(types.ACPResourceRingPolicy, policyID),
					Permission: types.ACPPermissionCreateRing,
				},
			},
			Actor: coretypes.NewActor(creatorDID),
		},
	})
	if err != nil {
		return err
	}
	if !resp.Valid {
		return errorsmod.Wrapf(types.ErrUnauthorizedRingCreate, "actor %s cannot create rings under policy %s", creatorDID, policyID)
	}
	return nil
}

// ensureZkTicketAuthAuthorized is the full authority check
// MsgSetZkTicketAuth/MsgRetireZkTicketAuth apply: actorDID is allowed
// either as the target's registered, non-archived ACP owner (no policy
// schema change required to use this -- it queries ACP's object
// registration record directly, the same "owner" relation acp_core's
// RegisterObjectCmd establishes, which every permission on every resource
// automatically includes via the discretionary transformer), or as
// whichever actor the target's own policy_id grants the
// ACPPermissionUpdateZkTicketAuth permission on (resource, objectID) --
// real ACP-governed delegation (declared permission + relation, granted
// via SetRelationship) instead of a bespoke orbis-chain field, so a
// policy's own relation graph is the only place "who besides the owner can
// manage this" is ever recorded.
//
// An archived object is rejected outright, before the permission fallback
// is even attempted: VerifyAccessRequest is a pure policy-graph check with
// no notion of object registration or archival at all (acp_core's
// authz_db.VerifyAccessRequest never consults it), so an actor who still
// holds the update_zk_ticket_auth relation on an archived object would
// otherwise bypass archival entirely. An object the creator never
// registered in ACP at all -- including one whose policy_id is just a
// placeholder string, never actually created -- is simply not an owner and
// not archived either, so it still falls through to the permission
// fallback like any other non-owner case (required today for
// require_ticket_and_acp's own secondary-identity check to ever succeed, which needs
// no ACP object registration up front). A policy that never declares this
// permission on the resource simply has no non-owner delegation available;
// VerifyAccessRequest's resulting error (e.g. "permission not found") is
// folded into the same ErrUnauthorizedZkTicketAuthUpdate as an ordinary
// denial, not leaked raw.
func (k *Keeper) ensureZkTicketAuthAuthorized(goCtx context.Context, policyID string, resource string, objectID string, actorDID string) error {
	ownerResp, err := k.GetAcpKeeper().ObjectOwner(goCtx, &acptypes.QueryObjectOwnerRequest{
		PolicyId: policyID,
		Object:   coretypes.NewObject(resource, objectID),
	})
	if err != nil {
		return err
	}
	if ownerResp.IsRegistered && ownerResp.GetRecord().GetArchived() {
		return errorsmod.Wrapf(types.ErrUnauthorizedZkTicketAuthUpdate,
			"object %s/%s under policy %s is archived", resource, objectID, policyID)
	}
	if owner := ownerResp.GetRecord().GetRelationship().GetSubject().GetActor(); ownerResp.IsRegistered && owner != nil && owner.Id == actorDID {
		return nil
	}

	permResp, err := k.GetAcpKeeper().VerifyAccessRequest(goCtx, &acptypes.QueryVerifyAccessRequestRequest{
		PolicyId: policyID,
		AccessRequest: &coretypes.AccessRequest{
			Operations: []*coretypes.Operation{
				{
					Object:     coretypes.NewObject(resource, objectID),
					Permission: types.ACPPermissionUpdateZkTicketAuth,
				},
			},
			Actor: coretypes.NewActor(actorDID),
		},
	})
	if err != nil || !permResp.Valid {
		return errorsmod.Wrapf(types.ErrUnauthorizedZkTicketAuthUpdate,
			"actor %s is not authorized to update zk_ticket_auth for %s/%s under policy %s", actorDID, resource, objectID, policyID)
	}
	return nil
}

func (k *Keeper) ensureRingUpdatePermission(goCtx context.Context, ring *types.Ring, updaterDID string) error {
	if ring.PolicyId == "" {
		return errorsmod.Wrap(types.ErrInvalidRing, "missing policy_id")
	}

	resp, err := k.GetAcpKeeper().VerifyAccessRequest(goCtx, &acptypes.QueryVerifyAccessRequestRequest{
		PolicyId: ring.PolicyId,
		AccessRequest: &coretypes.AccessRequest{
			Operations: []*coretypes.Operation{
				{
					Object:     coretypes.NewObject(types.ACPResourceRing, ring.Id),
					Permission: types.ACPPermissionUpdateRing,
				},
			},
			Actor: coretypes.NewActor(updaterDID),
		},
	})
	if err != nil {
		return err
	}
	if !resp.Valid {
		return errorsmod.Wrapf(types.ErrUnauthorizedRingUpdate, "actor %s cannot update ring %s", updaterDID, ring.Id)
	}
	return nil
}
