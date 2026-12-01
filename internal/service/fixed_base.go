package service

import "mirror/server/internal/domain"

func (s *Service) fixedBase(item *domain.Consultation) bool {
	return s.FixedWorkflow != "" && item.Studio != nil && item.Module != "pose" && item.Module != "skin"
}
func (s *Service) workflowID(item *domain.Consultation) string {
	if s.fixedBase(item) {
		return s.FixedWorkflow
	}
	return s.workflows[item.Module]
}
func fixedParameters(item *domain.Consultation, identity string) map[string]any {
	material := "无服装素材：忽略第二张参考图。"
	for _, v := range item.Studio.Look.Slots["tryon"].Items {
		if v.AssetURL != "" {
			material = "有服装素材：第二张图只提取完整造型中指定的目标衣物；忽略素材模特的头脸、体型、手脚和姿态，也忽略未指定的其他衣物。固定第一张人物的站姿、肩胯宽度与肢体长度，未指定替换的裤子、鞋等均保留第一张。"
			break
		}
	}
	preferences := material + "\n在第一张已确认人物原照片上做局部编辑，不重新生成整个人。以下是需要应用的完整造型状态；只编辑其中明确指定的区域，未列出的区域逐像素保留原照片。不使用上轮生成结果作为人物依据。\n" + lookDescription(item.Studio) + "\n本轮补充要求：" + item.Preferences
	if faceProtectedModule(item.Module) {
		preferences += "\n本轮是局部服饰编辑：不得改变脸部、头部方向和表情；妆容沿用已保存状态。第一张图的头身比例、肩宽、胯宽、躯干和四肢长度、站姿与拍摄视角必须保持。禁止瘦身、增肌、拉长腿、缩小头部、美颜和磨皮。保留完整头顶及双脚，不改成半身构图。仅允许指定衣物的布料、颜色、剪裁与自然褶皱改变。只换上衣时，裤子、腰线、双腿、鞋和脚的位置与形状均保持原照片，不能重新绘制；不能为了搭配上衣而改变其他衣物。"
	}
	if item.Studio.EditScope == "upper" {
		preferences += "\n上衣区域编辑约束：人物正面时必须保持正面，双肩朝向、肩线倾角、肘腕位置均照第一张，不能改成侧身展示服装。服装参考图只提供衣服款式，不提供人物姿势或构图。长袖必须沿原来手臂完整覆盖到原来的手腕，不得移动手臂或手。若目标是西装、夹克等外套，保留第一张已有内搭，不得把内搭删除后露出胸腹；仅替换指定外衣。"
	}
	return map[string]any{"photo_url": item.PhotoURL, "identity_url": identity, "garment_url": item.GarmentURL, "garment_type": "auto", "presentation": item.Presentation, "preferences": preferences, "adult_confirmed": true}
}
