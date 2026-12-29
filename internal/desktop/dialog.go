package desktop

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// NativePicker is never registered as a Wails service.
type NativePicker struct {
	App    *application.App
	Window application.Window
}

func (p *NativePicker) ChooseFiles() ([]string, error) {
	if p.App == nil || p.Window == nil {
		return nil, errors.New("桌面窗口尚未启动")
	}
	d := p.App.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title: "选择创作素材", ButtonText: "导入素材", CanChooseFiles: true, CanChooseDirectories: false,
		AllowsMultipleSelection: true, AllowsOtherFileTypes: false, Window: p.Window,
		Filters: []application.FileFilter{
			{DisplayName: "支持的图片、视频与音频", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif;*.mp4;*.mov;*.webm;*.mp3;*.wav"},
			{DisplayName: "图片", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.gif"},
			{DisplayName: "视频", Pattern: "*.mp4;*.mov;*.webm"},
		},
	})
	return d.PromptForMultipleSelection()
}

func (p *NativePicker) ChooseSave(filename, ext string) (string, error) {
	if p.App == nil || p.Window == nil {
		return "", errors.New("桌面窗口尚未启动")
	}
	d := p.App.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "保存素材", ButtonText: "保存", Filename: filename, CanCreateDirectories: true,
		AllowOtherFileTypes: false, HideExtension: false, Window: p.Window,
		Filters: []application.FileFilter{{DisplayName: "素材文件 (" + ext + ")", Pattern: "*" + ext}},
	})
	return d.PromptForSingleSelection()
}
