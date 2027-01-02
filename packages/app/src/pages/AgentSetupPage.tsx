// /agent-setup (DESIGN.md "Agent setup"): what a person gives the agents on all their machines.
import { SharedInstructionsPanel } from "../components/SharedInstructions.tsx";
import { PageHeader } from "../components/ui.tsx";
import { AGENT_SETUP_META } from "../lib/instructions.ts";

export function AgentSetupPage() {
  return (
    <>
      <PageHeader title="Agent setup" meta={AGENT_SETUP_META} />
      <div className="lg:max-w-[720px]"><SharedInstructionsPanel /></div>
    </>
  );
}
