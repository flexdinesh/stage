import type { Delivery, SendMessageRequest } from "../api/types.ts";

interface Operation {
  available: boolean;
  reason?: string;
}

export const deliveryLabel = { steer: "Steer", queue: "Queue", send: "Send" };
export const deliveryReceipt = { steer: "Steered", queue: "Queued", send: "Sent" };

/**
 * What the composer offers: `buttons` it enables; `blocked` the session refuses now though the connection offers
 * them (shown disabled, `notice` says why); `reasons` why the rest is unavailable.
 */
export interface ComposerDelivery {
  buttons: readonly Delivery[];
  blocked: readonly Delivery[];
  reasons: readonly string[];
  notice: readonly string[];
  /** Still reading what the session takes. */
  checking?: true;
}

const unavailable = (reason: string): ComposerDelivery => ({ buttons: [], blocked: [], reasons: [reason], notice: [] });
/** What the session takes is still being read: no reason to give yet. */
const CHECKING: ComposerDelivery = { buttons: [], blocked: [], reasons: [], notice: [], checking: true };

/**
 * `session`: the session's own availability (TaskDetail.sessionOperations). It only narrows `operations`: a
 * delivery the connection doesn't offer stays hidden with its reason.
 */
export function composerDelivery(
  state: string,
  operations: Partial<Record<Delivery, Operation>> | undefined,
  requests: { ready: boolean; count: number; unlisted?: string },
  harness: string,
  session?: Partial<Record<Delivery, Operation>>,
): ComposerDelivery {
  const candidates: readonly Delivery[] = state === "running" ? ["steer", "queue"] : ["send"];
  if (state === "needs_input") {
    if (!requests.ready) return CHECKING;
    if (requests.count > 0) return unavailable("Answer the pending requests above.");
    if (requests.unlisted) return unavailable(requests.unlisted);
  } else if (state !== "running" && state !== "done" && state !== "idle") {
    return unavailable(state === "launching" ? "Waiting for launch confirmation." : "This session is unavailable for messages.");
  }
  if (operations === undefined) return CHECKING;
  const offered = (delivery: Delivery) => operations[delivery]?.available === true;
  const refused = (delivery: Delivery) => offered(delivery) && session?.[delivery]?.available === false;
  const reasons = candidates.flatMap((delivery) => {
    if (offered(delivery)) return [];
    return [operations[delivery]?.reason?.trim() || `${deliveryLabel[delivery]} is unavailable in ${harness}.`];
  });
  const blocked = candidates.filter(refused);
  const notice = blocked.map((delivery) => session?.[delivery]?.reason?.trim() || `${deliveryLabel[delivery]} is unavailable for this session now.`);
  return {
    buttons: candidates.filter((delivery) => offered(delivery) && !refused(delivery)),
    blocked,
    reasons: [...new Set(reasons)],
    notice: [...new Set(notice)],
  };
}

export const MAX_MESSAGE_BYTES = 32 * 1024;
export const tooLong = (text: string): boolean => new TextEncoder().encode(text).length > MAX_MESSAGE_BYTES;
export const sendable = (text: string): boolean => text.trim() !== "" && !tooLong(text);

export const isSendKey = (e: { key: string; ctrlKey: boolean; metaKey: boolean; isComposing?: boolean }): boolean =>
  e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.isComposing;

export function sessionMessage(text: string, delivery: Delivery, state: string, revision: number): SendMessageRequest & { delivery: Delivery } {
  return delivery === "send" && state === "needs_input"
    ? { text, delivery, expectedStateRevision: revision }
    : { text, delivery };
}
