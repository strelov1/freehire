package main

import (
	"context"
	"encoding/xml"
	"errors"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// covetoProber validates a coveto tenant (the k<number> label of k60360.coveto.de) by counting
// the items of the RSS feed the adapter lists from. The channel title names the employer. A
// switched-off tenant serves an HTML notice instead of the feed, and an unresolvable host is a
// customer number nobody holds; both are a skip.
type covetoProber struct{}

func (covetoProber) probe(ctx context.Context, c httpClient, board string) (string, int, error) {
	if !sources.CovetoBoard.MatchString(board) {
		return "", 0, nil
	}
	var feed struct {
		XMLName xml.Name `xml:"rss"`
		Channel *struct {
			Title string     `xml:"title"`
			Items []struct{} `xml:"item"`
		} `xml:"channel"`
	}
	if err := c.GetXML(ctx, "https://"+board+".coveto.de/public/rss/", &feed); err != nil {
		// A status is the platform answering something other than a feed, which is worth seeing.
		// Anything else (HTML notice failing the decode, host not resolving) is an absent board.
		var se *sources.StatusError
		if errors.As(err, &se) {
			return "", 0, err
		}
		return "", 0, nil
	}
	if feed.Channel == nil {
		return "", 0, nil
	}
	name := strings.TrimSpace(feed.Channel.Title)
	if _, after, ok := strings.Cut(name, " bei "); ok {
		name = strings.TrimSpace(after)
	} else {
		name = ""
	}
	return name, len(feed.Channel.Items), nil
}
