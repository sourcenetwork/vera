package keeper

import (
	"context"

	"cosmossdk.io/store/prefix"
	storetypes "cosmossdk.io/store/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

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

// PutZkTicketAuthTombstone persists the revision past a RetireZkTicketAuth
// deletion of object_id's main record, one past the revision retirement
// actually read (see that handler in msg_server.go: it calls this with
// existing.Revision+1, not existing.Revision itself) -- so the exact
// revision a signed request could have been prepared against right before
// retirement can never again satisfy any later request's compare-and-swap.
// Without that +1, a SetZkTicketAuth signed and held back (a still-valid
// signer, an unused sequence) before retirement, expecting the very
// revision retirement reads, would still match this tombstone afterward
// and silently reinstall the retired authorization. A later
// SetZkTicketAuth reinstalling the same object_id for real reads this
// value as the revision to present, continuing the counter past it rather
// than resetting to 1. Outlives the record it was written for until a
// successful SetZkTicketAuth reinstalls object_id (DeleteZkTicketAuthTombstone,
// msg_server.go), at which point it is obsolete: the reinstalled record is
// now the authoritative revision, and if it is retired again a fresh
// tombstone is written from that record's own revision, never this stale
// one. Unlike the main record, not returned by GetZkTicketAuth -- it is an
// internal continuity marker, not part of the record's own content.
func (k *Keeper) PutZkTicketAuthTombstone(ctx context.Context, objectID string, revision uint64) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthTombstoneKeyPrefix))
	store.Set([]byte(objectID), sdk.Uint64ToBigEndian(revision))
}

// DeleteZkTicketAuthTombstone removes object_id's tombstone
// (PutZkTicketAuthTombstone), if one exists. Called once a SetZkTicketAuth
// reinstall succeeds: a tombstone alongside an active record for the same
// object_id is stale, unreachable state (GetZkTicketAuthRevision never
// reads it while the main record exists) that would otherwise persist
// forever and, left in genesis export alongside the now-active record,
// violate GenesisState.Validate's invariant that a tombstone exists only
// for a retired object_id.
func (k *Keeper) DeleteZkTicketAuthTombstone(ctx context.Context, objectID string) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthTombstoneKeyPrefix))
	store.Delete([]byte(objectID))
}

// GetZkTicketAuthRevision returns object_id's revision for a
// SetZkTicketAuth compare-and-swap: the installed record's own revision if
// one exists, else one past the last revision a prior installation
// reached before being retired (PutZkTicketAuthTombstone on why one past
// it, not that revision itself), else 0 for an object_id that has never
// had a side-record installed at all.
func (k *Keeper) GetZkTicketAuthRevision(ctx context.Context, objectID string) uint64 {
	if existing := k.GetZkTicketAuth(ctx, objectID); existing != nil {
		return existing.Revision
	}
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthTombstoneKeyPrefix))
	bz := store.Get([]byte(objectID))
	if bz == nil {
		return 0
	}
	return sdk.BigEndianToUint64(bz)
}

// GetAllZkTicketAuths returns every installed ZK ticket-authorization
// side-record, for genesis export.
func (k *Keeper) GetAllZkTicketAuths(ctx context.Context) []types.ZkTicketAuth {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthKeyPrefix))
	iterator := storetypes.KVStorePrefixIterator(store, []byte{})
	defer iterator.Close()

	var records []types.ZkTicketAuth
	for ; iterator.Valid(); iterator.Next() {
		var record types.ZkTicketAuth
		k.cdc.MustUnmarshal(iterator.Value(), &record)
		records = append(records, record)
	}
	return records
}

// GetAllZkTicketAuthTombstones returns every ZkTicketAuth tombstone
// (PutZkTicketAuthTombstone), for genesis export -- without these, a
// genesis round trip would silently undo the revision continuity they
// exist to preserve for already-retired object_ids.
func (k *Keeper) GetAllZkTicketAuthTombstones(ctx context.Context) []types.ZkTicketAuthTombstoneEntry {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, types.KeyPrefix(types.ZkTicketAuthTombstoneKeyPrefix))
	iterator := storetypes.KVStorePrefixIterator(store, []byte{})
	defer iterator.Close()

	var entries []types.ZkTicketAuthTombstoneEntry
	for ; iterator.Valid(); iterator.Next() {
		entries = append(entries, types.ZkTicketAuthTombstoneEntry{
			ObjectId: string(iterator.Key()),
			Revision: sdk.BigEndianToUint64(iterator.Value()),
		})
	}
	return entries
}

// resolveZkTicketAuthTarget finds objectID among this module's two kinds of
// ZK-ticket-authorizable object (KeyDerivation, Document) and returns its
// policy_id/resource -- the identity `ensureZkTicketAuthAuthorized`
// (MsgSetZkTicketAuth/MsgRetireZkTicketAuth's own authority check, see
// msg_server.go) checks against. Returns ErrZkTicketAuthTargetNotFound if
// objectID is neither.
func (k *Keeper) resolveZkTicketAuthTarget(ctx context.Context, objectID string) (policyID string, resource string, err error) {
	if kd := k.GetKeyDerivation(ctx, objectID); kd != nil {
		return kd.PolicyId, kd.Resource, nil
	}
	if doc := k.GetDocument(ctx, objectID); doc != nil {
		return doc.PolicyId, doc.Resource, nil
	}
	return "", "", types.ErrZkTicketAuthTargetNotFound
}
