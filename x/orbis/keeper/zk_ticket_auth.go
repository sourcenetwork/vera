package keeper

import (
	"context"

	"cosmossdk.io/store/prefix"
	"github.com/cosmos/cosmos-sdk/runtime"

	"github.com/sourcenetwork/vera/x/orbis/types"
)

// PutZkTicketAuth installs or overwrites the ZK ticket-authorization
// side-record for object_id, unconditionally. Named distinctly from the
// MsgServer's own SetZkTicketAuth RPC handler (which calls this) to avoid a
// method-name collision on *Keeper. Callers are responsible for the
// compare-and-swap revision check -- see that handler in msg_server.go.
func (k *Keeper) PutZkTicketAuth(ctx context.Context, record types.ZkTicketAuth) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthKeyPrefix))
	bz := k.cdc.MustMarshal(&record)
	store.Set([]byte(record.ObjectId), bz)
}

// GetZkTicketAuth returns the ZK ticket-authorization side-record for
// object_id, or nil if none has been installed -- absence is not an error,
// it means the object has no ZK ticket authorization configured.
func (k *Keeper) GetZkTicketAuth(ctx context.Context, objectID string) *types.ZkTicketAuth {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthKeyPrefix))
	bz := store.Get([]byte(objectID))
	if bz == nil {
		return nil
	}

	var record types.ZkTicketAuth
	k.cdc.MustUnmarshal(bz, &record)
	return &record
}

// DeleteZkTicketAuth removes the ZK ticket-authorization side-record for
// object_id, if one exists.
func (k *Keeper) DeleteZkTicketAuth(ctx context.Context, objectID string) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthKeyPrefix))
	store.Delete([]byte(objectID))
}

// resolveZkTicketAuthTarget finds objectID among this module's two kinds of
// ZK-ticket-authorizable object (KeyDerivation, Document) and returns its
// policy_id/resource -- the identity `ensureZkTicketAuthOwner`
// (MsgSetZkTicketAuth/MsgRetireZkTicketAuth's own authority check, see
// msg_server.go) looks up the ACP owner of. Returns
// ErrZkTicketAuthTargetNotFound if objectID is neither.
func (k *Keeper) resolveZkTicketAuthTarget(ctx context.Context, objectID string) (policyID string, resource string, err error) {
	if kd := k.GetKeyDerivation(ctx, objectID); kd != nil {
		return kd.PolicyId, kd.Resource, nil
	}
	if doc := k.GetDocument(ctx, objectID); doc != nil {
		return doc.PolicyId, doc.Resource, nil
	}
	return "", "", types.ErrZkTicketAuthTargetNotFound
}
