package audit

import "testing"

// TestWriteRejectsIncompleteEvent locks in the input validation:
// missing actor_type / subject_type / subject_id / event_type must
// fail at the call site rather than producing an unidentifiable row.
// We don't need a live DB for this - the validation runs before any
// query, so a nil pool is safe so long as we don't reach the insert.
func TestWriteRejectsIncompleteEvent(t *testing.T) {
	t.Parallel()

	s := New(nil)

	cases := []struct {
		name string
		ev   Event
	}{
		{"missing ActorType", Event{SubjectType: "card", SubjectID: "crd_x", EventType: "cards.issued"}},
		{"missing SubjectType", Event{ActorType: ActorSystem, SubjectID: "crd_x", EventType: "cards.issued"}},
		{"missing SubjectID", Event{ActorType: ActorSystem, SubjectType: "card", EventType: "cards.issued"}},
		{"missing EventType", Event{ActorType: ActorSystem, SubjectType: "card", SubjectID: "crd_x"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id, err := s.Write(t.Context(), tc.ev)
			if err == nil {
				t.Fatalf("expected error, got nil (id=%d)", id)
			}
			if id != 0 {
				t.Fatalf("expected id=0 on validation failure, got %d", id)
			}
		})
	}
}
