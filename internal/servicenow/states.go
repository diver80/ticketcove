package servicenow

import "github.com/diver80/ticketcove/internal/source"

// ServiceNow has no status category: every task table numbers its states
// its own way. These are the out-of-the-box values; instances may add more.
type stateMap struct {
	open, wip, done []string
	// waiting states stay in their column but are marked as on hold.
	waiting []string
}

var (
	// task and most of its children (sc_task, sc_req_item, …).
	taskStates = stateMap{
		open:    []string{"1", "-5"}, // Open, Pending
		wip:     []string{"2"},       // Work in Progress
		done:    []string{"3", "4", "7"},
		waiting: []string{"-5"},
	}
	tableStates = map[string]stateMap{
		"incident": {
			open:    []string{"1"},      // New
			wip:     []string{"2", "3"}, // In Progress, On Hold
			done:    []string{"6", "7", "8"},
			waiting: []string{"3"},
		},
		"change_request": {
			open: []string{"-5"},                        // New
			wip:  []string{"-4", "-3", "-2", "-1", "0"}, // Assess … Review
			done: []string{"3", "4"},
		},
		"problem": {
			open: []string{"101"},
			wip:  []string{"102", "103", "104"},
			done: []string{"106", "107"},
		},
	}
)

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// columnOf maps a record's state to a board column. A record that is no
// longer active is done whatever its state says; an unknown state of an
// active record counts as work in progress.
func columnOf(table, state, active string) (col source.Column, waiting bool) {
	if active == "false" || active == "0" {
		return source.ColumnDone, false
	}
	m, ok := tableStates[table]
	if !ok {
		m = taskStates
	}
	waiting = contains(m.waiting, state)
	switch {
	case contains(m.done, state):
		return source.ColumnDone, false
	case contains(m.open, state):
		return source.ColumnOpen, waiting
	}
	return source.ColumnWIP, waiting
}
