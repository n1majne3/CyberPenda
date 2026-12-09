package daemon_test

import (
	"reflect"
	"slices"
	"testing"
)

func TestWorkspaceNavigationIncludesBusyTaskOutsideRecentSummary(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID, created := navigationProjectWithTasks(t, server, profileID, "Busy", 7)
	for _, id := range created {
		waitForTaskTerminal(t, server, projectID, id)
	}

	_, _, projects, _ := getWorkspaceNavigationResponse(t, server, "")
	ordinary := navigationTaskIDs(projects[0])
	if len(ordinary) != 5 {
		t.Fatalf("ordinary inlined tasks = %d, want 5", len(ordinary))
	}

	var outside string
	for _, id := range created {
		if !slices.Contains(ordinary, id) {
			outside = id
			break
		}
	}
	if outside == "" {
		t.Fatalf("expected a Task outside the recent summary, created=%v ordinary=%v", created, ordinary)
	}

	bindBusyRuntime(t, server, outside)

	_, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "")
	if !changed {
		t.Fatalf("busy flip reported changed=false")
	}
	ids := navigationTaskIDs(projects[0])
	if len(ids) != 6 {
		t.Fatalf("inlined tasks = %d, want 5 ordinary + 1 busy: %v", len(ids), ids)
	}
	if ids[0] != outside {
		t.Fatalf("busy Task %q not promoted first: %v", outside, ids)
	}
	if !reflect.DeepEqual(ids[1:], ordinary) {
		t.Fatalf("ordinary summary changed after busy flip: before=%v after=%v", ordinary, ids[1:])
	}

	_, _, projects, _ = getWorkspaceNavigationResponse(t, server, "?selected_task="+outside)
	ids = navigationTaskIDs(projects[0])
	if len(ids) != 6 {
		t.Fatalf("busy+selected Task duplicated: %v", ids)
	}
	if ids[0] != outside {
		t.Fatalf("busy selected Task not promoted first: %v", ids)
	}

	for _, entry := range projects[0]["tasks"].([]any) {
		taskMap := entry.(map[string]any)
		if taskMap["id"] != outside {
			continue
		}
		activity, _ := taskMap["runtime_activity"].(map[string]any)
		if activity == nil || activity["liveness"] != "live" || activity["turn_activity"] != "busy" {
			t.Fatalf("busy Task runtime_activity = %#v, want live/busy", activity)
		}
	}
}

func TestWorkspaceNavigationIncludesSelectedTaskOutsideRecentSummary(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID, created := navigationProjectWithTasks(t, server, profileID, "Selected", 7)
	for _, id := range created {
		waitForTaskTerminal(t, server, projectID, id)
	}

	_, _, projects, _ := getWorkspaceNavigationResponse(t, server, "")
	ordinary := navigationTaskIDs(projects[0])
	outside := make([]string, 0, 2)
	for _, id := range created {
		if !slices.Contains(ordinary, id) {
			outside = append(outside, id)
		}
	}
	if len(outside) != 2 {
		t.Fatalf("expected two Tasks outside the recent summary, created=%v ordinary=%v", created, ordinary)
	}

	revision, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "?selected_task="+outside[0])
	if !changed {
		t.Fatalf("selection reported changed=false")
	}
	ids := navigationTaskIDs(projects[0])
	if len(ids) != 6 {
		t.Fatalf("inlined tasks = %d, want 5 ordinary + 1 selected: %v", len(ids), ids)
	}
	if ids[5] != outside[0] {
		t.Fatalf("selected Task not appended last: %v", ids)
	}
	if !reflect.DeepEqual(ids[:5], ordinary) {
		t.Fatalf("ordinary summary changed by selection: before=%v after=%v", ordinary, ids[:5])
	}

	_, changed, projects, _ = getWorkspaceNavigationResponse(t, server, "?selected_task="+outside[1])
	if !changed {
		t.Fatalf("selection change reported changed=false")
	}
	ids = navigationTaskIDs(projects[0])
	if ids[5] != outside[1] {
		t.Fatalf("second selection not appended last: %v", ids)
	}
	if !reflect.DeepEqual(ids[:5], ordinary) {
		t.Fatalf("ordinary summary changed by second selection: %v", ids[:5])
	}

	_, changed, _, _ = getWorkspaceNavigationResponse(t, server, "?revision="+revision+"&selected_task="+outside[1])
	if !changed {
		t.Fatalf("selection change under the old revision reported changed=false")
	}
}

func TestWorkspaceNavigationSelectedTaskWithinRecentSummary(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID, created := navigationProjectWithTasks(t, server, profileID, "SelectedRecent", 7)
	for _, id := range created {
		waitForTaskTerminal(t, server, projectID, id)
	}

	_, _, projects, _ := getWorkspaceNavigationResponse(t, server, "")
	ordinary := navigationTaskIDs(projects[0])
	recent := ordinary[0]

	revision, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "?selected_task="+recent)
	if !changed {
		t.Fatalf("selection reported changed=false")
	}
	ids := navigationTaskIDs(projects[0])
	if len(ids) != 5 {
		t.Fatalf("inlined tasks = %d, want the unchanged ordinary five: %v", len(ids), ids)
	}
	if !reflect.DeepEqual(ids, ordinary) {
		t.Fatalf("selecting a recent Task changed the summary: before=%v after=%v", ordinary, ids)
	}

	_, changed, _, _ = getWorkspaceNavigationResponse(t, server, "?revision="+revision+"&selected_task="+recent)
	if changed {
		t.Fatalf("same-selection refresh reported changed=true")
	}
	_ = projectID
}
