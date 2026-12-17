package main

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.SetName("拾诗")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	var a *poetryApp
	mygo.App.WhenReady(func() {
		dir, err := mygo.App.Path(mygo.PathUserData)
		var store *Store
		if err == nil {
			store, err = OpenStore(dir)
		}
		a = newPoetryApp(store)
		if err != nil {
			a.message.Set("无法打开本地诗词库：" + err.Error())
		}
		if store != nil {
			if err := a.loadPreferences(context.Background()); err != nil {
				a.message.Set("读取设置失败：" + err.Error())
			}
		}
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "拾诗", Width: 1240, Height: 820, MinWidth: 1040, MinHeight: 660,
			StateKey: "main", BackgroundColor: "light-dark(#faf8f3, #202321)",
			Content: ui.View(a.view),
		})
		mygo.App.SetMenu(a.menu())
		a.window.Update(a.loadCatalog)
	})
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if a != nil && a.window != nil {
			a.window.Show()
			a.window.Focus()
		}
	})
	mygo.App.OnWindowAllClosed(func() { mygo.App.Quit() })
	mygo.App.OnQuit(func() {
		if a != nil {
			a.cancel()
			a.workers.Wait()
			if a.store != nil {
				if err := a.store.Close(); err != nil {
					log.Print(err)
				}
			}
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
