package model

// migrateCreativeTables adds creative business tables while preserving existing records.
func migrateCreativeTables() error {
	if err := migrateSourceAssets(); err != nil {
		return err
	}
	return DB.AutoMigrate(
		&DirectorProject{}, &DirectorEpisode{}, &DirectorCharacter{},
		&DirectorScene{}, &DirectorProp{}, &DirectorStoryboard{},
		&DirectorImageGeneration{}, &DirectorVideoGeneration{},
		&DirectorEditProject{}, &DirectorAsset{}, &DirectorAssetCategory{},
		&DirectorModelSettings{}, &CanvasProject{}, &CanvasGeneration{},
	)
}
func GetUsernamesByIDs(ids []int) (map[int]string, error) {
	result := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var users []User
	if err := DB.Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		result[user.Id] = user.Username
	}
	return result, nil
}
