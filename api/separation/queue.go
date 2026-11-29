package separation

import (
	"slices"

	"practice-music/api/persist"
)

const maxQueued = 200

type Queued struct {
	SongID  int64   `json:"songId"`
	Title   string  `json:"title"`
	Options Options `json:"options"`
}

type Queue struct {
	Items []Queued `json:"items"`
}

func (q *Queue) Has(songID int64) bool {
	return slices.ContainsFunc(q.Items, func(item Queued) bool { return item.SongID == songID })
}

func (q *Queue) Add(item Queued, first bool) bool {
	item.Options = Clean(item.Options)
	q.Remove(item.SongID)
	if len(q.Items) >= maxQueued {
		return false
	}
	if first {
		q.Items = slices.Insert(q.Items, 0, item)
		return true
	}
	q.Items = append(q.Items, item)
	return true
}

func (q *Queue) Remove(songID int64) {
	q.Items = slices.DeleteFunc(q.Items, func(item Queued) bool { return item.SongID == songID })
}

func (q *Queue) Next() (Queued, bool) {
	if len(q.Items) == 0 {
		return Queued{}, false
	}
	item := q.Items[0]
	q.Items = slices.Delete(q.Items, 0, 1)
	return item, true
}

func (q *Queue) Snapshot() []Queued {
	if q.Items == nil {
		return []Queued{}
	}
	return slices.Clone(q.Items)
}

func LoadQueue(path string) Queue {
	var saved Queue
	if found, err := persist.Load(path, &saved); err != nil || !found {
		return Queue{}
	}
	out := Queue{}
	for _, item := range saved.Items {
		if item.SongID > 0 && !out.Has(item.SongID) {
			out.Add(item, false)
		}
	}
	return out
}

func SaveQueue(path string, running *Queued, q Queue) error {
	saved := Queue{Items: q.Snapshot()}
	if running != nil {
		saved.Items = slices.Insert(saved.Items, 0, *running)
	}
	return persist.Save(path, saved)
}

type Ranges [][2]int64

func (r Ranges) Add(start, end int64) Ranges {
	if end <= start {
		return r
	}
	all := append(slices.Clone(r), [2]int64{start, end})
	slices.SortFunc(all, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	out := Ranges{}
	for _, span := range all {
		if len(out) > 0 && span[0] <= out[len(out)-1][1] {
			out[len(out)-1][1] = max(out[len(out)-1][1], span[1])
			continue
		}
		out = append(out, span)
	}
	return out
}
