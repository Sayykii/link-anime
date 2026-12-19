package rss

import (
	"fmt"
	"os"
	"path/filepath"

	"link-anime/internal/linker"
	"link-anime/internal/models"
	"link-anime/internal/notify"
	"link-anime/internal/ws"
)

// AutoLinker handles automatic linking of completed RSS-matched downloads.
type AutoLinker struct {
	Hub         *ws.Hub
	Notifier    func() *notify.Notifier
	DownloadDir func() string
	MediaDir    func() string
	MoviesDir   func() string
	ShokoScan   func() // trigger shoko to import new files
	BeforeBatch func() error
	BeforeLink  func(models.LinkRequest) error
	OnLinked    func(models.LinkRequest)
}

// Link a verified completed torrent using its actual content name.
func (a *AutoLinker) Link(rule models.RSSRule, source string) error {
	if filepath.Base(source) != source || source == "." || source == ".." {
		return fmt.Errorf("invalid content name")
	}
	root := a.DownloadDir()
	if _, err := os.Lstat(filepath.Join(root, source)); err != nil {
		return fmt.Errorf("download unavailable at %s, check the download directory", source)
	}
	req := models.LinkRequest{
		Source: source,
		Type:   rule.MediaType,
		Name:   rule.ShowName,
		Season: rule.Season,
	}

	if a.BeforeLink != nil {
		if err := a.BeforeLink(req); err != nil {
			return err
		}
	}
	result, err := linker.LinkProtected(req, root, a.MediaDir(), a.MoviesDir(), a.Hub, a.BeforeBatch)
	if err != nil {
		return err
	}
	if result.Linked > 0 && a.OnLinked != nil {
		a.OnLinked(req)
	}
	if result.Failed > 0 {
		return fmt.Errorf("could not link %d files, review destinations", result.Failed)
	}
	if result.Linked == 0 && result.Skipped > 0 {
		return nil
	}

	// Broadcast success
	a.Hub.Broadcast(models.WSMessage{
		Type: "autolink_complete",
		Data: map[string]interface{}{
			"title":   source,
			"rule":    rule.Name,
			"linked":  result.Linked,
			"destDir": result.DestDir,
		},
	})

	// Send notification
	if n := a.Notifier(); n != nil {
		title := "Auto-linked: " + rule.ShowName
		msg := ""
		if rule.MediaType == "series" {
			msg = fmt.Sprintf("Linked to Season %d", rule.Season)
		} else {
			msg = "Linked movie"
		}
		n.Send(title, msg, []notify.Field{
			{Name: "Files", Value: fmt.Sprintf("%d", result.Linked)},
			{Name: "Size", Value: notify.FormatSize(result.Size)},
			{Name: "Source", Value: source},
		}, "green")
	}

	// Trigger Shoko to import new files
	if a.ShokoScan != nil {
		a.ShokoScan()
	}
	return nil
}
