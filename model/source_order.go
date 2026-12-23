package model

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// registerOrderMedia 登记已确认的媒体结果。文本、转写、空结果、失败订单和普通协议透传不产生文件素材。
func (o *ConsumeOrder) registerOrderMedia(tx *gorm.DB) error {
	if o.Capability != "image" && o.Capability != "video" && o.Capability != "audio" {
		return nil
	}
	for i, raw := range o.Results.Data {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		origin := AssetOrigin{Module: AssetSceneVideoFactory, Action: "director_" + o.Capability + "_generate", Type: "ai_generated", Client: "system"}
		task := strconv.FormatInt(o.ID, 10)
		title := "视频工厂"
		scene := AssetSceneVideoFactory
		switch o.Terms.Data.Business {
		case "canvas":
			// 该任务协议也被开放 API 使用，不能仅因模型或请求头而声称来自桌面客户端。
			s := SourceAsset{UserID: o.UserID, Library: "canvas", Name: "画布 " + task, AssetType: o.Capability, SourceURL: raw}
			origin.Module = "desktop-canvas"
			origin.Action = "canvas_" + o.Capability + "_generate"
			origin.Client = "unknown"
			origin.TaskID = task
			origin.Model = o.Model
			origin.Key = fmt.Sprintf("%s:%d", task, i)
			if err := RegisterSourceAsset(tx, &s, origin); err != nil {
				return err
			}
			continue
		case "workbench":
			scene = o.Terms.Data.WorkbenchModule
			if !WorkbenchModule(scene) {
				// 旧入口由客户端保存，禁止后端再登记一次。
				return nil
			}
			origin = WorkbenchOrigin(scene, "generate")
			title = workbenchTitle(scene)
		case "director":
			if i < len(o.GenerationIDs.Data) {
				origin.ObjectID = strconv.Itoa(o.GenerationIDs.Data[i])
			}
		default:
			continue
		}
		origin.TaskID = task
		origin.Model = o.Model
		origin.Key = fmt.Sprintf("%s:%d", task, i)
		a := DirectorAsset{UserID: o.UserID, Name: title, Scene: scene, Category: "generated", Type: o.Capability, URL: raw}
		if o.Capability == "video" {
			a.Duration = int(o.Quantity)
		}
		if err := RegisterDirectorAsset(tx, &a, origin); err != nil {
			return err
		}
	}
	return nil
}

// workbenchTitle 使用服务端业务名称，不把提示词或文件位置作为标题。
func workbenchTitle(scene string) string {
	switch scene {
	case AssetSceneTryOn:
		return "模特穿搭"
	case AssetSceneViralHero:
		return "爆款主图"
	case AssetSceneViralDesign:
		return "爆款设计"
	}
	return "图片工作台"
}

// WorkbenchImage 归档时只记录本服务实际写入的图片字节，远端结果保留链接。
type WorkbenchImage struct {
	URL      string
	FileSize int64
}

// RegisterWorkbenchResults 原站图片服务的每个成功结果按请求及位置登记，返回与旧素材接口一致的公开编号。
func RegisterWorkbenchResults(userID int, module, task, modelName string, images []WorkbenchImage) ([]int, error) {
	if SharedCreativeDB() || !WorkbenchModule(module) {
		return nil, nil
	}
	ids := make([]int, 0, len(images))
	err := DB.Transaction(func(tx *gorm.DB) error {
		for i, image := range images {
			origin := WorkbenchOrigin(module, "generate")
			origin.Model = modelName
			origin.TaskID = task
			origin.Key = fmt.Sprintf("%s:%d", task, i)
			a := DirectorAsset{UserID: userID, Name: workbenchTitle(module), Type: "image", Scene: module, Category: "generated", URL: image.URL, FileSize: image.FileSize}
			if err := RegisterDirectorAsset(tx, &a, origin); err != nil {
				return err
			}
			ids = append(ids, a.ID)
		}
		return nil
	})
	return ids, err
}
