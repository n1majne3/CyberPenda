package daemon_test

import (
	"testing"
)

func TestWorkspaceNavigationResponseStableAcrossIdenticalRefreshes(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID, created := navigationProjectWithTasks(t, server, profileID, "Stable", 6)
	for _, id := range created {
		waitForTaskTerminal(t, server, projectID, id)
	}

	_, _, projects, first := getWorkspaceNavigationResponse(t, server, "")
	_, _, _, second := getWorkspaceNavigationResponse(t, server, "")
	if first != second {
		t.Fatalf("identical refreshes diverged:\nfirst=%s\nsecond=%s", first, second)
	}
	if len(navigationTaskIDs(projects[0])) != 5 {
		t.Fatalf("inlined tasks = %d, want 5", len(navigationTaskIDs(projects[0])))
	}
}

func TestWorkspaceNavigationUnchangedRefreshAndRevisionAdvance(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID := createProject(t, server, `{"name":"Refresh","scope":{"domains":["example.com"]}}`)
	created := launchTaskForProject(t, server, profileID, projectID, "task")
	waitForTaskTerminal(t, server, projectID, created["id"].(string))

	revision, changed, projects, fullBody := getWorkspaceNavigationResponse(t, server, "")
	if !changed || len(projects) != 1 || revision == "" {
		t.Fatalf("initial navigation revision=%q changed=%v projects=%d", revision, changed, len(projects))
	}

	_, changed, projects, unchangedBody := getWorkspaceNavigationResponse(t, server, "?revision="+revision)
	if changed {
		t.Fatalf("unchanged refresh reported changed=true")
	}
	if len(projects) != 0 {
		t.Fatalf("unchanged refresh returned %d projects, want 0", len(projects))
	}
	if len(unchangedBody) >= len(fullBody) {
		t.Fatalf("unchanged refresh reserialized the projection: unchanged=%d full=%d", len(unchangedBody), len(fullBody))
	}

	_, changed, projects, _ = getWorkspaceNavigationResponse(t, server, "?revision=stale")
	if !changed || len(projects) != 1 {
		t.Fatalf("stale revision changed=%v projects=%d, want full resend", changed, len(projects))
	}

	launchTaskForProject(t, server, profileID, projectID, "task")
	nextRevision, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "?revision="+revision)
	if nextRevision == revision {
		t.Fatalf("revision did not advance after Task creation")
	}
	if !changed || len(projects) != 1 {
		t.Fatalf("post-change refresh changed=%v projects=%d, want full resend", changed, len(projects))
	}
}

func TestWorkspaceNavigationResponseSizeIndependentOfTaskHistory(t *testing.T) {
	smallServer, smallProfile := navigationFixture(t)
	navigationProjectWithHostTasks(t, smallServer, smallProfile, "SizeProject", 5)

	largeServer, largeProfile := navigationFixture(t)
	_, created := navigationProjectWithHostTasks(t, largeServer, largeProfile, "SizeProject", 205)

	_, _, smallProjects, smallBody := getWorkspaceNavigationResponse(t, smallServer, "")
	_, _, largeProjects, largeBody := getWorkspaceNavigationResponse(t, largeServer, "")
	if len(navigationTaskIDs(smallProjects[0])) != 5 {
		t.Fatalf("small workspace inlined %d tasks, want 5", len(navigationTaskIDs(smallProjects[0])))
	}
	if len(navigationTaskIDs(largeProjects[0])) != 5 {
		t.Fatalf("large workspace inlined %d tasks, want 5 (history=%d)", len(navigationTaskIDs(largeProjects[0])), len(created))
	}
	if diff := len(largeBody) - len(smallBody); diff > 2000 || diff < -2000 {
		t.Fatalf("navigation response size depends on history: small=%d bytes large=%d bytes (diff=%d)", len(smallBody), len(largeBody), diff)
	}
}
