// This opt-in exercise ships with the kit only. The project generator copies
// an explicit set of files, excluding this feature and its sample signer.
package main

import (
	"context"
	"errors"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/dezirosdk/sdk/examples/lab"
)

func init() {
	factories = append(factories, func(h *desktop) feature { return labFeature(h, lab.Run) })
}

type labState struct {
	phase  string
	result lab.Result
}

func labFeature(h *desktop, run func(context.Context) (lab.Result, error)) feature {
	state := ui.NewSignal(labState{})
	lifetime, end := context.WithCancel(h.ctx)
	var stop context.CancelFunc
	var workers sync.WaitGroup
	start := func(c *ui.Context) {
		if !h.live || lifetime.Err() != nil || stop != nil {
			return
		}
		ctx, cancel := context.WithCancel(lifetime)
		stop = cancel
		state.Set(labState{phase: "running"})
		workers.Add(1)
		go func() {
			defer workers.Done()
			r, err := run(ctx)
			if lifetime.Err() != nil {
				return
			}
			c.Post(func() {
				if lifetime.Err() != nil {
					return
				}
				stop = nil
				defer cancel()
				switch {
				case err != nil && !errors.Is(err, context.Canceled):
					state.Set(labState{phase: "failed"})
				case ctx.Err() != nil || err != nil:
					state.Set(labState{phase: "cancelled"})
				case !r.Removed:
					state.Set(labState{phase: "failed"})
				default:
					state.Set(labState{phase: "done", result: r})
				}
			})
		}()
	}

	panel := func(c *ui.Context, k controls.Kit, l locale) {
		ui.DynamicOn(state.Get, func(st labState) {
			done := st.phase == "done"
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(l.pick("离线更新演练", "Offline update demo")).Style(s.FontSize(19), s.FontWeight(650), s.Grow(1))
				switch st.phase {
				case "running", "stopping":
					k.Button(c, controls.ButtonOptions{Label: l.text("cancel"), Disabled: st.phase == "stopping"}).OnClick(func() {
						if stop != nil {
							stop()
							state.Set(labState{phase: "stopping"})
						}
					})
				default:
					label := l.pick("开始演练", "Run demo")
					if st.phase != "" {
						label = l.pick("再试一次", "Run again")
					}
					k.Button(c, controls.ButtonOptions{Label: label, Primary: true}).OnClick(func() { start(c) })
				}
			})
			caption := l.pick("用两个只含文本的样本，看看更新服务如何处理以下情况。", "Try two text-only releases and see how the checks respond.")
			switch st.phase {
			case "done":
				caption = l.pick("四项检查通过，临时文件已清理。", "All four checks passed. Temporary files removed.")
			case "running":
				caption = l.pick("正在创建样本并验证更新…", "Creating samples and verifying updates…")
			case "stopping":
				caption = l.pick("正在取消并清理文件…", "Cancelling and cleaning up…")
			case "cancelled":
				caption = l.text("CANCELLED")
			case "failed":
				caption = l.pick("演练未完成。请检查临时目录的权限和可用空间。", "Demo incomplete. Check your temporary folder and free space.")
			}
			resultColor := func() s.Color {
				if done {
					return k.Theme(c).Accent
				}
				return k.Theme(c).TextMuted
			}
			ui.Text(caption).Role(ui.RoleStatus).Style(s.FontSize(14), s.Wrap(true), s.TextColor(resultColor))
			ui.Divider().Style(s.Background(func() s.Color { return k.Theme(c).Border }))
			row := func(label, expected, actual string) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					ui.Text(label).Style(s.FontSize(15), s.FontWeight(550), s.Grow(1))
					if done {
						expected = actual
					}
					ui.Text(expected).Style(s.FontSize(14), s.TextColor(resultColor))
				})
			}
			r := st.result
			row(l.pick("连续发布", "Two signed releases"), l.pick("验证两个版本的签名", "Verify both signatures"), r.First+"   →   "+r.Second)
			row(l.pick("文件被篡改", "Modified file"), l.pick("丢弃下载", "Discard the download"), l.pick("已丢弃  ", "Discarded  ")+string(r.ChangedBytes))
			row(l.pick("重放旧目录", "Old catalog"), l.pick("阻止回退", "Prevent rollback"), l.pick("已拒绝  ", "Rejected  ")+string(r.Rollback))
			row(l.pick("并发写入冲突", "Stale writer"), l.pick("保留新目录", "Keep the current catalog"), l.pick("已阻止  ", "Blocked  ")+string(r.StaleWriter))
		})
	}
	return feature{id: "lab", panel: panel, release: func() { end(); workers.Wait() },
		hint: func(l locale) string {
			return l.pick("演练全程离线，不安装软件。", "This demo stays offline and installs nothing.")
		}}
}
