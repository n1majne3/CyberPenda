package daemon_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestWorkspaceNavigationWithoutTasks(t *testing.T) {
	for _, withProject := range []bool{false, true} {
		name := "no Projects"
		if withProject {
			name = "Project without Tasks"
		}
		t.Run(name, func(t *testing.T) {
			server := newDaemon(t)
			var projectID string
			if withProject {
				projectID = createProject(t, server, `{"name":"Empty","scope":{"domains":["example.com"]}}`)
			}

			revision, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "")
			if revision == "" || !changed || projects == nil {
				t.Fatalf("initial navigation revision=%q changed=%v projects=%v", revision, changed, projects)
			}
			if withProject {
				if len(projects) != 1 || projects[0]["id"] != projectID {
					t.Fatalf("navigation Projects=%v, want Project %s", projects, projectID)
				}
				tasks, ok := projects[0]["tasks"].([]any)
				if !ok || len(tasks) != 0 {
					t.Fatalf("navigation Tasks=%v, want an empty array", projects[0]["tasks"])
				}
			} else if len(projects) != 0 {
				t.Fatalf("navigation Projects=%v, want an empty array", projects)
			}

			refreshedRevision, changed, projects, _ := getWorkspaceNavigationResponse(t, server, "?revision="+revision)
			if refreshedRevision != revision || changed || projects == nil || len(projects) != 0 {
				t.Fatalf("unchanged navigation revision=%q changed=%v projects=%v", refreshedRevision, changed, projects)
			}
		})
	}
}

func TestWorkspaceNavigationReturnsEveryProjectWithBoundedTasks(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID := createProject(t, server, `{"name":"Bounded","scope":{"domains":["example.com"]}}`)
	for i := 0; i < 7; i++ {
		launchTaskForProject(t, server, profileID, projectID, "task")
	}

	projects := getWorkspaceNavigation(t, server)
	if len(projects) != 1 {
		t.Fatalf("navigation projects = %d, want 1", len(projects))
	}
	tasks, _ := projects[0]["tasks"].([]any)
	if len(tasks) != 5 {
		t.Fatalf("inlined tasks = %d, want bounded at 5", len(tasks))
	}
}

func TestWorkspaceNavigationExcludesSoftDeletedTasks(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID := createProject(t, server, `{"name":"Deleted","scope":{"domains":["example.com"]}}`)
	kept := launchTaskForProject(t, server, profileID, projectID, "kept")
	deleted := launchTaskForProject(t, server, profileID, projectID, "deleted")
	waitForTaskTerminal(t, server, projectID, kept["id"].(string))
	waitForTaskTerminal(t, server, projectID, deleted["id"].(string))

	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/projects/"+projectID+"/tasks/"+deleted["id"].(string), nil)
	deleteResp := httptest.NewRecorder()
	server.ServeHTTP(deleteResp, deleteReq)
	if deleteResp.Code != http.StatusNoContent && deleteResp.Code != http.StatusOK {
		t.Fatalf("delete task status=%d body=%s", deleteResp.Code, deleteResp.Body.String())
	}

	projects := getWorkspaceNavigation(t, server)
	tasks, _ := projects[0]["tasks"].([]any)
	ids := make([]string, 0, len(tasks))
	for _, entry := range tasks {
		if taskMap, ok := entry.(map[string]any); ok {
			if id, ok := taskMap["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	for _, id := range ids {
		if id == deleted["id"] {
			t.Fatalf("soft-deleted task %s appeared in navigation", id)
		}
	}
	foundKept := false
	for _, id := range ids {
		if id == kept["id"] {
			foundKept = true
		}
	}
	if !foundKept {
		t.Fatalf("kept task missing from navigation, ids=%v", ids)
	}
}

func TestWorkspaceNavigationMatchesPerProjectListDecoration(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID := createProject(t, server, `{"name":"Decoration","scope":{"domains":["example.com"]}}`)
	created := launchTaskForProject(t, server, profileID, projectID, "decoration task")
	taskID, _ := created["id"].(string)
	waitForTaskTerminal(t, server, projectID, taskID)
	bindLiveIdleRuntime(t, server, taskID)

	projects := getWorkspaceNavigation(t, server)
	if len(projects) != 1 {
		t.Fatalf("navigation projects = %d, want 1", len(projects))
	}
	tasks, _ := projects[0]["tasks"].([]any)
	var navTask map[string]any
	for _, entry := range tasks {
		if taskMap, ok := entry.(map[string]any); ok && taskMap["id"] == taskID {
			navTask = taskMap
		}
	}
	if navTask == nil {
		t.Fatalf("task %s missing from navigation tasks", taskID)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/tasks", nil)
	listResp := httptest.NewRecorder()
	server.ServeHTTP(listResp, listReq)
	if listResp.Code != http.StatusOK {
		t.Fatalf("list tasks status=%d body=%s", listResp.Code, listResp.Body.String())
	}
	var listBody struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode task list: %v", err)
	}
	var listed map[string]any
	for _, entry := range listBody.Tasks {
		if entry["id"] == taskID {
			listed = entry
		}
	}
	if listed == nil {
		t.Fatalf("task %s missing from per-Project list", taskID)
	}

	if !reflect.DeepEqual(navTask["runtime_activity"], listed["runtime_activity"]) {
		t.Fatalf("runtime_activity diverged: navigation=%#v list=%#v", navTask["runtime_activity"], listed["runtime_activity"])
	}
}

func TestWorkspaceNavigationComputesProjectLastActivityFromTasks(t *testing.T) {
	server, profileID := navigationFixture(t)
	projectID := createProject(t, server, `{"name":"Activity","scope":{"domains":["example.com"]}}`)
	created := launchTaskForProject(t, server, profileID, projectID, "recent task")

	projects := getWorkspaceNavigation(t, server)
	if len(projects) != 1 {
		t.Fatalf("navigation projects = %d, want 1", len(projects))
	}
	lastActivity, ok := projects[0]["last_activity_at"].(string)
	if !ok || lastActivity == "" {
		t.Fatalf("navigation project missing last_activity_at: %#v", projects[0]["last_activity_at"])
	}
	taskUpdated, _ := created["updated_at"].(string)
	if taskUpdated != "" && lastActivity < taskUpdated {
		t.Fatalf("last_activity_at %q predates task updated_at %q", lastActivity, taskUpdated)
	}
}

func TestWorkspaceNavigationScalesToOneRequestForManyProjects(t *testing.T) {
	server, profileID := navigationFixture(t)
	type launchedTask struct {
		projectID string
		taskID    string
	}
	launched := make([]launchedTask, 0, 246)
	for i := 0; i < 123; i++ {
		projectID := createProject(t, server, `{"name":"P","scope":{"domains":["example.com"]}}`)
		for j := 0; j <= i%3; j++ {
			created := launchTaskForProject(t, server, profileID, projectID, "task")
			launched = append(launched, launchedTask{
				projectID: projectID,
				taskID:    created["id"].(string),
			})
		}
	}
	for _, current := range launched {
		waitForTaskTerminal(t, server, current.projectID, current.taskID)
	}

	revision, changed, projects, fullBody := getWorkspaceNavigationResponse(t, server, "")
	if !changed {
		t.Fatalf("initial navigation changed=false")
	}
	if len(projects) != 123 {
		t.Fatalf("navigation projects = %d, want 123", len(projects))
	}
	for index, summary := range projects {
		tasks, _ := summary["tasks"].([]any)
		if len(tasks) > 5 {
			t.Fatalf("project %d inlined %d tasks, want <= 5", index, len(tasks))
		}
	}

	_, changed, projects, unchangedBody := getWorkspaceNavigationResponse(t, server, "?revision="+revision)
	if changed {
		t.Fatalf("unchanged refresh reported changed=true")
	}
	if len(projects) != 0 {
		t.Fatalf("unchanged refresh returned %d projects, want 0", len(projects))
	}
	if len(unchangedBody) >= len(fullBody)/10 || len(unchangedBody) > 1024 {
		t.Fatalf("unchanged refresh transfer too large: unchanged=%d bytes full=%d bytes", len(unchangedBody), len(fullBody))
	}
}
