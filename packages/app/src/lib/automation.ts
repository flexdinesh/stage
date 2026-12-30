// Teams v1 automation pauses and resume (docs/api/shared-work.md#automation, #899). Pure: no React, no platform. Stage pauses a
// schedule's fires, or a task's automatic start, when an editor without Start changed its instructions or its
// authorizer lost the destination; only the server reports a pause, and only a person with Start resumes it.
import type { AutomationView } from "../api/types.ts";

/** What the paused work is: a schedule's fires or one task's automatic start. */
export type AutomationSubject = "schedule" | "task";

export interface AutomationPause {
  /** Why it paused, the server's reason in words. */
  reason: string;
  /** What the viewer can do about it. */
  next: string;
  /** The short words for a row's meta line. */
  short: string;
  canResume: boolean;
  /** The instructions revision a resume confirms. */
  revision: number;
}

const LEAD: Record<AutomationSubject, string> = { schedule: "Scheduled runs are paused", task: "Its automatic start is paused" };

function why(reason: string | undefined): { text: string; short: string } {
  switch (reason) {
    case "confirmation_required":
      return { text: "its instructions were changed by someone who can't start work at this destination", short: "needs confirmation" };
    case "access_lost":
      return { text: "the person who authorized it lost access to this destination", short: "access lost" };
    case "authorization_required":
      return { text: "it was set up before Teams and no one has authorized it yet", short: "needs authorization" };
    default:
      return { text: "Stage needs someone to authorize it again", short: "needs authorization" };
  }
}

/** The pause the server reports, in words; null while active or when the server reports none (legacy, personal). */
export function automationPause(a: AutomationView | undefined, subject: AutomationSubject): AutomationPause | null {
  if (a === undefined || a.state !== "paused") return null;
  const { text, short } = why(a.reason);
  return {
    reason: `${LEAD[subject]}: ${text}.`,
    next: a.canResume
      ? "Review the current instructions on this page, then resume."
      : "Someone who can use this destination can review and resume it.",
    short,
    canResume: a.canResume,
    revision: a.revision,
  };
}

/** The inline confirm's question: resuming makes the viewer the authorizer of these exact instructions. */
export function resumeQuestion(subject: AutomationSubject): string {
  return subject === "schedule"
    ? "Resume as you? Future runs start on your access, with the instructions on this page."
    : "Resume as you? Stage starts it on your access, with the instructions on this page.";
}

/**
 * A refused resume, in words: the work stays paused and its data refreshes so the next look shows the current
 * instructions and access. Null for an error this does not know (shown as is).
 */
export function resumeFailure(err: unknown): string | null {
  if (typeof err !== "object" || err === null || !("code" in err)) return null;
  switch (err.code) {
    case "automation_revision_changed":
      return "The instructions changed meanwhile. Still paused: review them again, then resume.";
    case "destination_unavailable":
      return "You can't use this destination now. Still paused: someone with access can resume it.";
    default:
      return null;
  }
}
