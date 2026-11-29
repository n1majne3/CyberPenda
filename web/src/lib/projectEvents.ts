export const PROJECT_COUNTS_CHANGED_EVENT = "cyberpenda:project-counts-changed";

export function notifyProjectCountsChanged() {
  window.dispatchEvent(new Event(PROJECT_COUNTS_CHANGED_EVENT));
}
