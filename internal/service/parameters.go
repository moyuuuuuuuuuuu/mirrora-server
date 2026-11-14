package service

import "mirror/server/internal/domain"

// Advisor and try-on workflows have different published input contracts.
func workflowParameters(item *domain.Consultation, identityURLs ...string) map[string]any {
	preferences := item.Preferences
	if summary := lookDescription(item.Studio); summary != "" {
		preferences += "\n已保存的完整造型状态（本次只修改当前模块，其余延续，不重置）：\n" + summary
	}
	if faceProtectedModule(item.Module) {
		preferences = "脸部属于不可编辑保护区。保持头部朝向、位置、表情、脸型和肤色不变，不要让衣物或新增配饰遮挡面部。只编辑面部以外用户指定的衣服或配饰。\n" + preferences
	}
	if label := map[string]string{"hair": "发型与发色", "makeup": "妆容", "outfit": "服装穿搭", "accessories": "配饰"}[item.Module]; label != "" {
		preferences = "本次编辑范围：" + label + "。只修改这个范围内用户要求的部分。输出单张完整效果图，禁止分屏、拼图、前后对比、文字、水印。\n用户要求：" + preferences
	}
	if item.ParentConsultationID != "" {
		preferences = "这张输入照片是用户当前选中的形象版本。请在此版本上局部编辑，只修改本次要求的内容；保持人物身份、构图、背景和未要求修改的发型、妆容、服装、配饰不变。不要重置为其他造型。\n本次要求：" + preferences
	}
	params := map[string]any{"photo_url": item.PhotoURL, "preferences": preferences}
	if len(identityURLs) > 0 && identityURLs[0] != "" {
		params["identity_url"] = identityURLs[0]
		params["preferences"] = "固定身份约束：原始 identity_url 是人物五官、脸型、年龄、肤色与真实皮肤纹理的唯一身份依据；photo_url 只参考当前造型与构图。不得继承当前结果中的变脸、磨皮和塑料感。严格保留原始人物身份和身体比例；仅在用户指定的范围调整发型、妆容、衣服或配饰，禁止额外美颜。\n" + preferences
	}
	if item.Module == "tryon" {
		params["garment_url"] = item.GarmentURL
		params["garment_type"] = "auto"
		params["presentation"] = item.Presentation
		params["adult_confirmed"] = true
	} else {
		params["gender"] = item.Presentation
		params["include_beauty"] = item.Module == "hair" && item.IncludeBeauty
	}
	return params
}
