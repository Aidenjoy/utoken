package model

// migrateSourceAssets preserves the source and channel-copy tables used by the gateway.
func migrateSourceAssets() error {
	if err := DB.AutoMigrate(&SourceAsset{}, &Asset{}, &AssetGroup{}); err != nil {
		return err
	}
	return backfillSourceAssetRefIDs()
}
