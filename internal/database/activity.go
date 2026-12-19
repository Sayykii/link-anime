package database

import (
	"log"
	"time"
)

type Event struct {
	ID          int64     `json:"id"`
	Created     time.Time `json:"created"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	Detail      string    `json:"detail"`
	Attention   bool      `json:"attention"`
	Target      string    `json:"target"`
	Ref         string    `json:"ref,omitempty"`
	MatchID     int64     `json:"matchId,omitempty"`
	MatchStatus string    `json:"matchStatus,omitempty"`
}

// A newer event for the same operation resolves its previous alert. The
// previous event stays in the timeline for diagnosis.
func Record(kind, ref, title, detail, target string, attention bool) {
	if DB == nil {
		return
	}
	if err := record(kind, ref, title, detail, target, attention); err != nil {
		log.Printf("record activity: %v", err)
	}
}

func record(kind, ref, title, detail, target string, attention bool) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ref != "" {
		if _, err = tx.Exec("UPDATE activity SET attention=0 WHERE kind=? AND ref=? AND attention=1", kind, ref); err != nil {
			return err
		}
	}
	_, err = tx.Exec("INSERT INTO activity(kind,ref,title,detail,target,attention) VALUES(?,?,?,?,?,?)", kind, ref, title, detail, target, attention)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func Events(before int64, attention bool, kind string, limit int) ([]Event, error) {
	rows, err := DB.Query(`SELECT a.id,a.created,a.kind,a.title,a.detail,a.attention,a.target,a.ref,COALESCE(m.id,0),COALESCE(m.status,'')
 FROM activity a LEFT JOIN rss_matches m ON a.kind='rss' AND a.attention=1 AND a.ref LIKE 'match/%' AND m.id=CAST(substr(a.ref,7) AS INTEGER)
 WHERE (?=0 OR a.id<?) AND (?=0 OR a.attention=1) AND (?='' OR a.kind=?) ORDER BY a.id DESC LIMIT ?`, before, before, attention, kind, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Created, &e.Kind, &e.Title, &e.Detail, &e.Attention, &e.Target, &e.Ref, &e.MatchID, &e.MatchStatus); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func Resolve(kind, ref string) {
	if _, err := DB.Exec("UPDATE activity SET attention=0 WHERE kind=? AND ref=? AND attention=1", kind, ref); err != nil {
		log.Printf("resolve activity: %v", err)
	}
}
