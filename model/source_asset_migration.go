package model

// migrateSourceAssets preserves the source and channel-copy tables used by the gateway.
func migrateSourceAssets() error {
	// Backfill before index creation when an older deployment already has the
	// column and historical rows may still share an empty reference.
	migrator := DB.Migrator()
	if migrator.HasTable(&SourceAsset{}) && migrator.HasColumn(&SourceAsset{}, "ref_id") {
		if err := backfillSourceAssetRefIDs(); err != nil {
			return err
		}
	}
	if err := DB.AutoMigrate(&SourceAsset{}, &Asset{}, &AssetGroup{}); err != nil {
		return err
	}
	return backfillSourceAssetRefIDs()
}
