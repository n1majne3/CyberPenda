import { coreEn, coreZh } from "./resources/core";
import { navigationEn, navigationZh } from "./resources/navigation";
import { projectsEn, projectsZh } from "./resources/projects";
import { sessionsEn, sessionsZh } from "./resources/sessions";
import { tasksEn, tasksZh } from "./resources/tasks";
import { launchEn, launchZh } from "./resources/launch";
import { dashboardEn, dashboardZh } from "./resources/dashboard";

export const en = {
  ...coreEn,
  ...navigationEn,
  ...projectsEn,
  ...sessionsEn,
  ...tasksEn,
  ...launchEn,
  ...dashboardEn,
} as const;

export type TranslationKey = keyof typeof en;

export const zhCN: Record<TranslationKey, string> = {
  ...coreZh,
  ...navigationZh,
  ...projectsZh,
  ...sessionsZh,
  ...tasksZh,
  ...launchZh,
  ...dashboardZh,
};
