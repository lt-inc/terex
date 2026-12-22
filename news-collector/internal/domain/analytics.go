package domain

import "time"

type ChannelReach struct {
	Posts    int   `json:"posts"`
	Views    int64 `json:"views"`
	Comments int64 `json:"comments"`
	Forwards int64 `json:"forwards"`
	Partial  bool  `json:"partial"`
}

type ChannelStats struct {
	ID      int64         `json:"id"`
	Title   string        `json:"title"`
	ChatID  string        `json:"chat_id"`
	Checked *time.Time    `json:"checked"`
	Issue   string        `json:"issue"`
	Polling bool          `json:"polling"`
	Members *int          `json:"members"`
	AsOf    *time.Time    `json:"as_of"`
	Change  *int          `json:"change"`
	Start   *time.Time    `json:"start"`
	Trend   []int         `json:"trend"`
	Joined  int64         `json:"joined"`
	Left    int64         `json:"left"`
	Reach   *ChannelReach `json:"reach"`
	ReachAt *time.Time    `json:"reach_at"`
}
