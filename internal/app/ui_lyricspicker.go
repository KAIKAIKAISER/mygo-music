package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/netease"
)

// savedLyric stores a listener's manually chosen lyrics for a specific track
// so replays use the chosen lyrics immediately without hitting auto-match again.
type savedLyric struct {
	SongID      int64  `json:"songId"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	LyricsLRC   string `json:"lrc"`
	Translation string `json:"trans,omitempty"`
	CoverURL    string `json:"coverUrl,omitempty"`
}

type lyricsStore struct {
	mu    sync.RWMutex
	items map[string]savedLyric
	path  string
}

func trackLyricKey(source, id string) string {
	return source + "\x00" + id
}

func loadLyricsStore() *lyricsStore {
	s := &lyricsStore{
		items: make(map[string]savedLyric),
	}
	if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
		s.path = filepath.Join(dir, "lyrics-choices.json")
		if b, err := os.ReadFile(s.path); err == nil {
			_ = json.Unmarshal(b, &s.items)
			if s.items == nil {
				s.items = make(map[string]savedLyric)
			}
		}
	}
	return s
}

func (s *lyricsStore) get(source, id string) *music.Lyrics {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	item, ok := s.items[trackLyricKey(source, id)]
	s.mu.RUnlock()
	if !ok || item.LyricsLRC == "" {
		return nil
	}
	return &music.Lyrics{
		LRC:         item.LyricsLRC,
		Translation: item.Translation,
	}
}

func (s *lyricsStore) has(source, id string) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	_, ok := s.items[trackLyricKey(source, id)]
	s.mu.RUnlock()
	return ok
}

func (s *lyricsStore) set(source, id string, item savedLyric) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.items[trackLyricKey(source, id)] = item
	s.saveLocked()
	s.mu.Unlock()
}

func (s *lyricsStore) remove(source, id string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.items, trackLyricKey(source, id))
	s.saveLocked()
	s.mu.Unlock()
}

func (s *lyricsStore) saveLocked() {
	if s.path == "" {
		return
	}
	b, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
	_ = os.WriteFile(s.path, b, 0o600)
}

type lyricsPicker struct {
	open        *ui.Signal[bool]
	query       *ui.Signal[string]
	rev         *ui.Signal[int]
	track       *music.Track
	searching   bool
	searched    bool
	searchGen   int
	results     []netease.MatchResult
	selected    int
	previewGen  int
	previewBusy bool
	previewLRC  string
	previewTr   string
	previewRows []lyrics.Line
	applyOnLoad bool
	scroll      *ui.ScrollState
	previewSc   *ui.ScrollState
}

func (d *lyricsPicker) init() {
	if d.open == nil {
		d.open = ui.NewSignal(false)
	}
	if d.query == nil {
		d.query = ui.NewSignal("")
	}
	if d.rev == nil {
		d.rev = ui.NewSignal(0)
	}
	if d.scroll == nil {
		d.scroll = ui.NewScrollState()
	}
	if d.previewSc == nil {
		d.previewSc = ui.NewScrollState()
	}
}

func (d *lyricsPicker) changed() {
	d.init()
	bump(d.rev)
}

var (
	neteaseSearchLyrics = netease.Search
	neteaseFetchLyrics  = netease.FetchLyrics
)

// openLyricsPicker opens the manual lyrics selection dialog for tr,
// bringing the main window forward if triggered from desktop lyrics.
func (a *app) openLyricsPicker(tr *music.Track) {
	if tr == nil {
		return
	}
	a.showMain()
	copyTr := *tr
	d := &a.lyricsPick
	d.init()
	d.track = &copyTr
	d.query.Set(netease.SuggestQuery(tr.ArtistNames(), tr.Name))
	d.searching = false
	d.searched = false
	d.results = nil
	d.selected = -1
	d.previewBusy = false
	d.previewLRC = ""
	d.previewTr = ""
	d.previewRows = nil
	d.applyOnLoad = false
	d.scroll.ScrollTo(0, 0)
	d.previewSc.ScrollTo(0, 0)
	d.open.Set(true)
	a.searchLyricsPicker()
	d.changed()
}

func (a *app) searchLyricsPicker() {
	d := &a.lyricsPick
	d.init()
	q := strings.TrimSpace(d.query.Peek())
	if q == "" {
		return
	}
	d.searchGen++
	gen := d.searchGen
	d.searching = true
	d.searched = false
	d.results = nil
	d.selected = -1
	d.previewLRC = ""
	d.previewTr = ""
	d.previewRows = nil
	d.previewBusy = false
	d.applyOnLoad = false
	d.scroll.ScrollTo(0, 0)
	d.changed()

	go func() {
		res := neteaseSearchLyrics(q, 12)
		a.post(func() {
			if gen != a.lyricsPick.searchGen || !a.lyricsPick.open.Peek() {
				return
			}
			a.lyricsPick.searching = false
			a.lyricsPick.searched = true
			a.lyricsPick.results = res
			if len(res) > 0 {
				a.previewPickedLyric(0)
			} else {
				a.lyricsPick.changed()
			}
		})
	}()
}

func (a *app) previewPickedLyric(idx int) {
	d := &a.lyricsPick
	d.init()
	if idx < 0 || idx >= len(d.results) {
		return
	}
	d.selected = idx
	d.previewGen++
	gen := d.previewGen
	d.previewBusy = true
	d.previewLRC = ""
	d.previewTr = ""
	d.previewRows = nil
	d.applyOnLoad = false
	d.previewSc.ScrollTo(0, 0)
	songID := d.results[idx].SongID
	d.changed()

	go func() {
		lrc, trans := neteaseFetchLyrics(songID)
		var rows []lyrics.Line
		if lrc != "" {
			rows = lyrics.FromSource(&music.Lyrics{
				LRC:         lrc,
				Translation: trans,
			})
		}
		a.post(func() {
			if gen != a.lyricsPick.previewGen || !a.lyricsPick.open.Peek() {
				return
			}
			a.lyricsPick.previewBusy = false
			a.lyricsPick.previewLRC = lrc
			a.lyricsPick.previewTr = trans
			a.lyricsPick.previewRows = rows
			a.lyricsPick.changed()
			if a.lyricsPick.applyOnLoad {
				a.lyricsPick.applyOnLoad = false
				a.applyPickedLyric()
			}
		})
	}()
}

func (a *app) applyPickedLyric() {
	d := &a.lyricsPick
	d.init()
	if d.track == nil || d.selected < 0 || d.selected >= len(d.results) {
		return
	}
	if d.previewBusy {
		d.applyOnLoad = true
		d.changed()
		return
	}
	if len(d.previewRows) == 0 && d.previewLRC == "" {
		a.toast.Set(T("This track has no timed lyrics"))
		return
	}

	cand := d.results[d.selected]
	lines := d.previewRows
	if len(lines) == 0 {
		lines = lyrics.FromSource(&music.Lyrics{
			LRC:         d.previewLRC,
			Translation: d.previewTr,
		})
	}
	if len(lines) == 0 {
		a.toast.Set(T("This track has no timed lyrics"))
		return
	}

	if a.lyricsChoices != nil {
		a.lyricsChoices.set(d.track.Source, d.track.ID, savedLyric{
			SongID:      cand.SongID,
			Title:       cand.Title,
			Artist:      cand.Artist,
			LyricsLRC:   d.previewLRC,
			Translation: d.previewTr,
			CoverURL:    cand.CoverURL,
		})
	}

	if a.pl != nil {
		if cur := a.pl.Current(); cur != nil && cur.Source == d.track.Source && cur.ID == d.track.ID {
			if cur.Album.ImageURL == "" && cand.CoverURL != "" {
				cur.Album.ImageURL = cand.CoverURL
			}
			a.pl.ApplyLyrics(lines)
		}
	}
	if a.desktopLyrics != nil {
		a.desktopLyrics.redraw()
	}
	a.toast.Set(Tf("Switched lyrics to “%s”", cand.Title))
	d.open.Set(false)
}

func (a *app) resetPickedLyric() {
	d := &a.lyricsPick
	d.init()
	if d.track == nil {
		return
	}
	if a.lyricsChoices != nil {
		a.lyricsChoices.remove(d.track.Source, d.track.ID)
	}
	if a.pl != nil {
		if cur := a.pl.Current(); cur != nil && cur.Source == d.track.Source && cur.ID == d.track.ID {
			a.pl.ReloadLyrics()
		}
	}
	if a.desktopLyrics != nil {
		a.desktopLyrics.redraw()
	}
	a.toast.Set(T("Restored default lyrics matching"))
	d.open.Set(false)
}

func (a *app) lyricsPickerDialog() {
	p := a.pal
	d := &a.lyricsPick
	d.init()
	ui.DialogBase(d.open, func(backdrop, panel ui.Element) {
		backdrop.Style(style.Background(style.RGBA(0, 0, 0, 0.42)))
		panel.Key("lyrics-picker").Style(
			style.Width(540), style.Padding(22), style.Radius(18), style.Gap(14),
			style.Background(p.bg), style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Shadow(style.BoxShadow{X: 0, Y: 24, Blur: 60, Spread: -12, Color: style.RGBA(0, 0, 0, 0.45)}),
			dialogAnim,
			style.Enter(style.Opacity(0), style.Scale(0.94)),
			style.Exit(style.Opacity(0), style.Scale(0.96)),
		)

		// Header
		ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(T("Choose Lyrics")).Style(style.FontSize(17), style.FontWeight(700), style.TextColor(p.text))
				ui.Dynamic(func() {
					d.rev.Get()
					if d.track != nil {
						sub := d.track.Name
						if art := d.track.ArtistNames(); art != "" {
							sub += " — " + art
						}
						ui.Text(sub).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
					}
				})
			})
			ui.Dynamic(func() {
				d.rev.Get()
				if d.track != nil && a.lyricsChoices.has(d.track.Source, d.track.ID) {
					pillButton(iconRefresh, T("Reset to Default"), p.hover.Over(p.bg), p.text).
						Key("reset-lyrics").
						Style(style.Height(28), style.PaddingX(11)).
						OnClick(func() { a.resetPickedLyric() })
				}
			})
		})

		// Search input row
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.TextInput(d.query).
				Placeholder(T("Search NetEase Cloud Music by song or artist…")).
				OnSubmit(func() { a.searchLyricsPicker() }).
				Key("lyrics-query").
				Label(T("Choose Lyrics")).
				Style(style.Grow(1), style.MinWidth(0), style.FontSize(13.5)).
				AutoFocus()
			pillButtonDyn(
				func() *ui.SVG { return iconSearch },
				func() string {
					d.rev.Get()
					if d.searching {
						return T("Searching…")
					}
					return T("Search")
				},
				p.accent, p.onAccent,
			).Key("search-lyrics").
				Style(style.Height(34), style.PaddingX(14)).
				Disabled(func() bool {
					d.rev.Get()
					return strings.TrimSpace(d.query.Get()) == "" || d.searching
				}).
				OnClick(func() { a.searchLyricsPicker() })
		})

		// Candidate results list
		ui.Box().Style(
			style.Height(220), style.Radius(12),
			style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Background(p.sidebar), style.Padding(6),
		).Children(func() {
			ui.Dynamic(func() {
				d.rev.Get()
				if d.searching {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(T("Searching…")).Style(style.FontSize(13), style.TextColor(p.muted))
					})
					return
				}
				if len(d.results) == 0 {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(0, 16)).Children(func() {
						msg := T("No matching lyrics found. Try editing the keywords.")
						if !d.searched {
							msg = T("Search NetEase Cloud Music by song or artist…")
						}
						ui.Text(msg).Style(style.FontSize(13), style.TextColor(p.muted), style.TextAlign(style.Center))
					})
					return
				}
				ui.ScrollView().Key("cand-scroll").Style(style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(d.scroll).Children(func() {
					ui.Column().Style(style.Gap(3)).Children(func() {
						for idx, item := range d.results {
							i := idx
							it := item
							selected := i == d.selected
							hovered := ui.NewSignal(false)
							row := ui.ButtonBase().Key(i).Style(
								style.Padding(8, 10), style.Radius(9), style.Align(style.Center),
								style.Dynamic(func() style.Attr {
									if selected {
										return style.Of(
											style.Background(p.accent.Alpha(0.15)),
											style.BorderWidth(1),
											style.BorderColor(p.accent.Alpha(0.5)),
										)
									}
									if hovered.Get() {
										return style.Of(style.Background(p.hover.Over(p.sidebar)), style.BorderWidth(0))
									}
									return style.Of(style.Background(style.Transparent), style.BorderWidth(0))
								}),
							).FocusRing(false).Label(it.Title).OnHover(func(in bool) {
								hovered.Set(in)
							}).OnClick(func() {
								if selected && !d.previewBusy && len(d.previewRows) > 0 {
									a.applyPickedLyric()
								} else {
									a.previewPickedLyric(i)
								}
							})
							row.Children(func() {
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
										titleCol := p.text
										if selected {
											titleCol = p.accent
										}
										ui.Text(it.Title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(titleCol), style.SingleLine(true))
										meta := it.Artist
										if it.Album != "" {
											if meta != "" {
												meta += " · "
											}
											meta += it.Album
										}
										ui.Text(meta).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
									})
									if it.Duration > 0 {
										ui.Text(clock(it.Duration)).Style(style.FontSize(11.5), style.FontFeatures("tnum"), style.TextColor(p.faint))
									}
								})
							})
						}
					})
				})
			})
		})

		// Lyrics preview box
		ui.Box().Style(
			style.Height(112), style.Radius(12),
			style.BorderWidth(1), style.BorderColor(p.hairline),
			style.Background(p.sidebar), style.Padding(10, 12),
		).Children(func() {
			ui.Dynamic(func() {
				d.rev.Get()
				if d.selected < 0 {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(T("Loading lyrics preview…")).Style(style.FontSize(12), style.TextColor(p.faint))
					})
					return
				}
				if d.previewBusy {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(T("Loading lyrics preview…")).Style(style.FontSize(12.5), style.TextColor(p.muted))
					})
					return
				}
				if len(d.previewRows) == 0 {
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(T("This track has no timed lyrics")).Style(style.FontSize(12.5), style.TextColor(p.muted))
					})
					return
				}
				ui.ScrollView().Key("preview-scroll").Style(style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(d.previewSc).Children(func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						for i, l := range d.previewRows {
							if i >= 24 {
								break
							}
							ui.Text(l.Text).Key(i).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true))
							if l.Translation != "" {
								ui.Text(l.Translation).Key(-i-1).Style(style.FontSize(11.5), style.TextColor(p.muted), style.SingleLine(true))
							}
						}
					})
				})
			})
		})

		// Footer actions
		ui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
			ui.Text(func() string {
				d.rev.Get()
				if d.selected >= 0 && !d.previewBusy && len(d.previewRows) > 0 {
					if d.previewTr != "" {
						return T("Includes translation")
					}
					return T("Original lyrics only")
				}
				return ""
			}).Style(style.FontSize(12), style.TextColor(p.muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))

			pillButton(nil, T("Cancel"), p.hover.Over(p.bg), p.text).Key("cancel").OnClick(func() {
				d.open.Set(false)
			})
			pillButton(nil, T("Apply Lyrics"), p.accent, p.onAccent).Key("apply").
				Disabled(func() bool {
					d.rev.Get()
					return !(d.selected >= 0 && (d.previewBusy || len(d.previewRows) > 0))
				}).
				OnClick(func() {
					a.applyPickedLyric()
				})
		})
	})
}
