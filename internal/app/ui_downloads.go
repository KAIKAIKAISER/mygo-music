package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

func (a *app) chooseDownloadFolder() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            a.win,
			Title:             T("Change Download Folder"),
			Directory:         true,
			Multiple:          false,
			CreateDirectories: true,
		})
		if err == nil && len(paths) > 0 && paths[0] != "" {
			newDir := paths[0]
			a.post(func() {
				a.settings.DownloadDir = newDir
				a.settings.save()
				bump(a.settingsRev)
				a.toast.Set(Tf("Download directory changed to %s", newDir))
				bump(a.downloadRev)
			})
		}
	}()
}

func (a *app) downloadSearchField(p palette) {
	focused := ui.NewSignal(false)
	field := ui.Row().Style(
		style.Height(30), style.Width(200), style.Radius(8), style.Align(style.Center),
		style.BorderWidth(1),
		style.Dynamic(func() style.Attr {
			if focused.Get() {
				return style.Of(
					style.Background(p.bg),
					style.Shadow(style.BoxShadow{Spread: 3, Color: p.accent.Alpha(0.25)}),
					style.BorderColor(p.accent),
				)
			}
			return style.Of(
				style.Background(p.hover),
				style.BorderColor(p.hairline),
			)
		}),
	)
	placeholder := T("Search downloaded songs")
	field.Children(func() {
		ui.TextInputBase(a.downloadFilter).
			Placeholder(placeholder).
			Key("dl-filter").
			Ref(&a.downloadFilterBox).
			Style(style.Grow(1), style.MinWidth(0), style.PaddingStart(29), style.PaddingEnd(9), style.FontSize(12.5)).
			Label(placeholder).
			OnFocus(func(f bool) { focused.Set(f) })
		ui.Icon(iconSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.muted), style.Position(style.Absolute), style.Left(9), style.Top(8.5)).IgnoreInput(true)
	})
}

type dlListItem struct {
	kind int // 0 header, 1 downloaded, 2 downloading, 3 empty
	idx  int
	id   string
}

func filterDownloadCompleted(completed []*DownloadItem, rawFilter string) ([]*DownloadItem, []music.Track) {
	filter := strings.ToLower(strings.TrimSpace(rawFilter))
	var items []*DownloadItem
	var tracks []music.Track
	for _, it := range completed {
		if filter != "" {
			name := strings.ToLower(it.Track.Name)
			artist := strings.ToLower(it.Track.ArtistNames())
			if !strings.Contains(name, filter) && !strings.Contains(artist, filter) {
				continue
			}
		}
		items = append(items, it)
		tracks = append(tracks, it.AsTrack())
	}
	return items, tracks
}

func (a *app) downloadsPage() {
	mgr := a.downloadMgr
	if mgr == nil {
		return
	}
	p := a.pal

	header := func() {
		ui.Column().Style(style.Padding(0, 0, 24, 0), style.Gap(20)).Children(func() {
			// Top Banner
			ui.Row().Style(style.Gap(28), style.Align(style.End)).Children(func() {
				ui.Box().Style(
					style.Width(180), style.Height(180), style.Radius(14),
					style.Align(style.Center), style.Justify(style.Center),
					style.Shadow(style.BoxShadow{X: 0, Y: 18, Blur: 40, Spread: -10, Color: p.cardShade}),
					style.TextColor(white),
					ui.GradientFill(ui.LinearGradient{Angle: 135, Oklab: true, From: style.Oklch(0.65, 0.18, 240), To: style.Oklch(0.55, 0.22, 290)}),
				).Children(func() { ui.Icon(iconDownload).Style(style.Width(72), style.Height(72)) })

				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(8)).Children(func() {
					ui.Text(T("Downloads")).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.accent))
					ui.Text(T("Download Management")).Style(style.FontSize(28), style.FontWeight(800), style.LetterSpacing(-0.6))

					// Stats info
					ui.Text(func() string {
						a.downloadRev.Get()
						completed := mgr.CompletedItems()
						var totalBytes int64
						for _, it := range completed {
							totalBytes += it.TotalBytes
						}
						statsText := Tf("%d songs", len(completed))
						if totalBytes > 0 {
							statsText = fmt.Sprintf("%s · %s %s", statsText, T("Used"), formatBytes(totalBytes))
						}
						return statsText
					}).Style(style.FontSize(13), style.TextColor(p.muted))

					// Directory info & actions
					ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(6, 0, 0, 0)).Children(func() {
						ui.Text(func() string {
							a.settingsRev.Get()
							return Tf("Storage location: %s", a.downloadDir())
						}).Style(style.FontSize(12), style.TextColor(p.faint), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
						pillButton(nil, T("Change Folder"), p.hover.Over(p.bg), p.text).Key("change-dir").Style(style.Height(28), style.PaddingX(12)).OnClick(func() {
							a.chooseDownloadFolder()
						})
						pillButton(iconFolder, T("Open Folder"), p.hover.Over(p.bg), p.text).Key("open-dir").Style(style.Height(28), style.PaddingX(12)).OnClick(func() {
							openInFileManager(a.downloadDir())
						})
					})
				})
			})

			// Controls & Tabs
			counts := ui.NewMemo(func() [2]int {
				a.downloadRev.Get()
				return [2]int{len(mgr.CompletedItems()), len(mgr.ActiveAndQueuedItems())}
			})
			ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(counts.Get, func(cnt [2]int) {
					segmented(a.downloadTab, nil, Tf("Downloaded (%d)", cnt[0]), Tf("Downloading (%d)", cnt[1]))
				})

				ui.Dynamic(func() {
					a.downloadRev.Get()
					tab := a.downloadTab.Get()
					completed := mgr.CompletedItems()
					activeTasks := mgr.ActiveAndQueuedItems()
					if tab == 0 {
						_, filteredTracks := filterDownloadCompleted(completed, a.downloadFilter.Get())
						if len(filteredTracks) > 0 {
							a.playButtons(filteredTracks)
						}
						if len(completed) > 0 {
							pillButton(iconTrash, T("Clear History"), p.hover.Over(p.bg), p.muted).Key("clear-completed").OnClick(func() {
								mgr.ClearCompleted()
							})
						}
						return
					}
					if len(activeTasks) > 0 {
						hasFailed := false
						for _, it := range activeTasks {
							if it.Status == DownloadFailed {
								hasFailed = true
								break
							}
						}
						if hasFailed {
							pillButton(iconRefresh, T("Retry All"), p.hover.Over(p.bg), p.text).Key("retry-all").OnClick(func() {
								for _, it := range activeTasks {
									if it.Status == DownloadFailed {
										mgr.Retry(it.ID)
									}
								}
							})
						}
						pillButton(iconX, T("Cancel All"), p.hover.Over(p.bg), p.muted).Key("cancel-all").OnClick(func() {
							for _, it := range activeTasks {
								if it.Status == DownloadActive || it.Status == DownloadQueued {
									mgr.Cancel(it.ID)
								}
							}
						})
					}
				})

				ui.Box().Style(style.Grow(1))
				ui.Show(func() bool { return a.downloadTab.Get() == 0 }, func() {
					a.downloadSearchField(p)
				})
			})
		})
	}

	top, bottom := a.insets()
	itemsMemo := ui.NewMemoFunc(func() []dlListItem {
		a.downloadRev.Get()
		tab := a.downloadTab.Get()
		items := []dlListItem{{kind: 0}}
		if tab == 0 {
			completed := mgr.CompletedItems()
			filteredCompleted, _ := filterDownloadCompleted(completed, a.downloadFilter.Get())
			if len(filteredCompleted) == 0 {
				items = append(items, dlListItem{kind: 3, id: "empty-dl"})
			} else {
				for i, it := range filteredCompleted {
					items = append(items, dlListItem{kind: 1, idx: i, id: it.ID})
				}
			}
		} else {
			activeTasks := mgr.ActiveAndQueuedItems()
			if len(activeTasks) == 0 {
				items = append(items, dlListItem{kind: 3, id: "empty-active"})
			} else {
				for i, it := range activeTasks {
					items = append(items, dlListItem{kind: 2, idx: i, id: it.ID})
				}
			}
		}
		return items
	}, slices.Equal)

	l := ui.List(itemsMemo, func(it dlListItem) dlListItem { return it }, func(it dlListItem, _ ui.ListRow) {
		switch it.kind {
		case 0:
			ui.Column().Children(header)
		case 1:
			completed := mgr.CompletedItems()
			filteredCompleted, filteredTracks := filterDownloadCompleted(completed, a.downloadFilter.Peek())
			if it.idx < len(filteredCompleted) {
				a.downloadedRow(filteredCompleted, filteredTracks, it.idx)
			}
		case 2:
			activeTasks := mgr.ActiveAndQueuedItems()
			if it.idx < len(activeTasks) {
				a.downloadingRow(activeTasks[it.idx])
			}
		case 3:
			if a.downloadTab.Peek() == 0 {
				msg := T("No downloaded songs yet")
				if strings.TrimSpace(a.downloadFilter.Peek()) != "" {
					msg = T("No songs match the filter")
				}
				a.empty(msg)
			} else {
				a.empty(T("No downloading tasks"))
			}
		}
	}).Style(
		style.Grow(1),
		style.Padding(top+pageGap, pagePad-12, bottom+32, pagePad-12),
	)
	l.Key(a.route.Peek()).TrackScroll(a.pageScroll).ScrollbarInsets(style.Pad(top, 0, bottom, 0))
}

func (a *app) downloadedRow(items []*DownloadItem, tracks []music.Track, i int) {
	p := a.pal
	it := items[i]
	tr := &tracks[i]
	hovered := ui.NewSignal(false)
	playing := ui.NewMemo(func() bool { return sameTrack(a.ps.track.Get(), tr) })
	bg := ui.AnimateColorTo(func() style.Color {
		if playing.Get() {
			return p.accent.Alpha(0.09)
		}
		if hovered.Get() {
			return p.hover
		}
		return style.Transparent
	}, ui.Animation{Duration: 100 * time.Millisecond})

	row := ui.ButtonBase().Key(it.ID).Style(
		style.Height(54), style.PaddingX(12), style.Gap(14), style.Radius(10),
		style.Align(style.Center), style.Background(bg.Get),
	).FocusRing(false).Label(tr.Name).ContextMenu(a.songItems(tr, "")).OnHover(func(in bool) {
		hovered.Set(in)
	})
	row.OnClick(func() {
		if sameTrack(a.pl.Current(), tr) {
			if !a.pl.Playing() && !a.pl.Loading() {
				a.pl.TogglePlay()
			}
			return
		}
		a.pl.PlayTrack(tracks, i)
	})
	row.Children(func() {
		// Index or play indicator
		ui.Box().Style(style.Width(26), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Dynamic(func() {
				switch {
				case playing.Get():
					a.nowPlayingBars()
				case hovered.Get():
					ui.Icon(iconPlay).Style(style.Width(13), style.Height(13), style.TextColor(p.text))
				default:
					ui.Textf("%d", i+1).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(p.faint))
				}
			})
		})
		// Cover
		a.cover(tr.Album.ImageURL, 96, 38, 6)
		// Title and Artist
		ui.Column().Style(style.Grow(3), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(tr.Name).Style(
				style.FontSize(14), style.FontWeight(500), style.SingleLine(true),
				style.TextColor(func() style.Color {
					if playing.Get() {
						return p.accent
					}
					return p.text
				}),
			)
			a.artistLinks(tr, p.muted, p.text).Style(style.FontSize(12.5), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		})
		// File format & size badge
		ext := it.Ext
		if ext == "" {
			ext = strings.ToUpper(strings.TrimPrefix(filepath.Ext(it.Path), "."))
		} else {
			ext = strings.ToUpper(ext)
		}
		badgeText := ext
		if sizeStr := formatBytes(it.TotalBytes); sizeStr != "" && it.TotalBytes > 0 {
			badgeText = ext + " · " + sizeStr
		}
		ui.Box().Style(style.Padding(3, 8), style.Radius(6), style.Background(p.hover)).Children(func() {
			ui.Text(badgeText).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.faint), style.SingleLine(true))
		})
		// Action buttons (Open Folder, Delete)
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Show(hovered.Get, func() {
				iconButton(iconFolder, 14, p.muted, T("Open in Folder")).Key("open-folder-" + it.ID).OnClick(func() {
					openInFileManager(it.Path)
				})
				iconButton(iconTrash, 14, p.muted, T("Delete Download")).Key("del-download-" + it.ID).OnClick(func() {
					a.downloadMgr.Delete(it.ID, true)
				})
			})
		})
		// Duration
		ui.Text(clock(tr.Length())).Style(
			style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.faint),
			style.Width(44), style.TextAlign(style.End),
		)
	})
}

func (a *app) downloadingRow(it *DownloadItem) {
	p := a.pal
	card := ui.Column().Key(it.ID).Style(
		style.Padding(12, 14), style.Radius(10), style.Gap(8),
		style.Background(p.hover.Alpha(0.6)), style.Margin(0, 0, 6, 0),
	)
	card.Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
			// Cover
			a.cover(it.Track.Album.ImageURL, 96, 38, 6)
			// Info
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(it.Track.Name).Style(style.FontSize(14), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true))
				ui.Text(it.Track.ArtistNames()).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
			})
			// Status text
			ui.Column().Style(style.Align(style.End), style.Gap(2)).Children(func() {
				switch it.Status {
				case DownloadActive:
					pct := int(it.Progress * 100)
					if pct > 100 {
						pct = 100
					}
					statusStr := fmt.Sprintf("%d%%", pct)
					if it.TotalBytes > 0 {
						statusStr = fmt.Sprintf("%s / %s (%d%%)", formatBytes(it.BytesDone), formatBytes(it.TotalBytes), pct)
					}
					ui.Text(statusStr).Style(style.FontSize(12.5), style.FontFeatures("tnum"), style.TextColor(p.accent), style.SingleLine(true))
				case DownloadQueued:
					ui.Text(T("Queued")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
				case DownloadFailed:
					errText := T("Download Failed")
					if it.Error != "" {
						errText += ": " + it.Error
					}
					ui.Text(errText).Style(style.FontSize(12), style.TextColor(style.Hex("#ff4d4f")), style.SingleLine(true))
				case DownloadCancelled:
					ui.Text(T("Cancelled")).Style(style.FontSize(12.5), style.TextColor(p.muted), style.SingleLine(true))
				}
			})
			// Controls
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if it.Status == DownloadActive || it.Status == DownloadQueued {
					iconButton(iconX, 15, p.muted, T("Cancel")).Key("cancel-" + it.ID).OnClick(func() {
						a.downloadMgr.Cancel(it.ID)
					})
				} else if it.Status == DownloadFailed || it.Status == DownloadCancelled {
					iconButton(iconRefresh, 15, p.muted, T("Retry")).Key("retry-" + it.ID).OnClick(func() {
						a.downloadMgr.Retry(it.ID)
					})
					iconButton(iconTrash, 15, p.muted, T("Delete")).Key("del-" + it.ID).OnClick(func() {
						a.downloadMgr.Delete(it.ID, false)
					})
				}
			})
		})
		// Progress bar (if active)
		if it.Status == DownloadActive {
			prog := it.Progress
			if prog < 0 {
				prog = 0
			} else if prog > 1 {
				prog = 1
			}
			ui.Box().Style(style.Height(4), style.Radius(2), style.Background(p.hairline)).Draw(func(painter *ui.Painter, r ui.Rect) {
				if prog > 0 {
					painter.Fill(ui.Rect{
						X: r.X,
						Y: r.Y,
						W: r.W * prog,
						H: r.H,
					}, p.accent, 2)
				}
			})
		}
	})
}
