package apppopup

import "testing"

func TestDeferredSummaryOnePopupPerGroupInArrivalOrder(t *testing.T) {
	var d deferredPopups
	if !d.empty() {
		t.Fatal("new collection is not empty")
	}
	d.add(Message{Title: "bob", Body: "Now in “main”", Group: GroupPresence})
	d.add(Message{Title: "alice · main", Body: "first", Group: GroupMessage})
	d.add(Message{Title: "Microphone off", Body: "Ctrl + Alt + M", Group: GroupHotkey})
	d.add(Message{Title: "carol", Body: "Now in “main”", Group: GroupPresence})
	d.add(Message{Title: "bob", Body: "Now in “main”", Group: GroupPresence})
	d.add(Message{Title: "dave · main", Body: "second"})
	d.add(Message{Title: "Microphone on", Body: "Ctrl + Alt + M", Group: GroupHotkey})
	d.add(Message{Title: "erin · main", Body: "third", Group: GroupMessage})

	got := d.summary()
	want := []Message{
		{Title: "bob, carol", Body: "Now in “main”", Group: GroupPresence},
		{Title: "erin · main (+2)", Body: "third", Group: GroupMessage},
		{Title: "Microphone on", Body: "Ctrl + Alt + M", Group: GroupHotkey},
	}
	if len(got) != len(want) {
		t.Fatalf("summary = %d popups, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Title != want[i].Title || got[i].Body != want[i].Body || got[i].Group != want[i].Group {
			t.Fatalf("popup %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if !d.empty() || len(d.summary()) != 0 {
		t.Fatal("summary did not empty the collection")
	}
}

func TestDeferredSingletonKeepsPopupAndClick(t *testing.T) {
	var d deferredPopups
	clicked := false
	d.add(Message{Title: "alice · main", Body: "hi", OnClick: func() { clicked = true }})
	got := d.summary()
	if len(got) != 1 || got[0].Title != "alice · main" || got[0].Body != "hi" || got[0].OnClick == nil {
		t.Fatalf("summary = %+v", got)
	}
	got[0].OnClick()
	if !clicked {
		t.Fatal("click action lost")
	}
}

func TestDeferredPresenceListIsBounded(t *testing.T) {
	var d deferredPopups
	for i := 0; i < maxDeferredTitles+5; i++ {
		d.add(Message{Title: string(rune('A' + i)), Group: GroupPresence})
	}
	if got := d.summary(); len(got) != 1 || len([]rune(got[0].Title)) != maxDeferredTitles*3-2 {
		t.Fatalf("presence summary = %+v", got)
	}
}
