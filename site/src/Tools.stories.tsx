import type { Meta, StoryObj } from "@storybook/react-vite";
import { DoctorDemo } from "./components/DoctorDemo";
import { LintDemo } from "./components/LintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { ReleaseDemo } from "./components/ReleaseDemo";
import { Setup } from "./components/Setup";
import { VisualDiffDemo } from "./components/VisualDiffDemo";

const meta = {
  title: "Tools",
  decorators: [
    (Story, context) => context.name === "Setup" ? <Story /> : (
      <main className="wrap" style={{ paddingBlock: 32 }}>
        <div className="demo"><Story /></div>
      </main>
    ),
  ],
} satisfies Meta;
export default meta;

type Story = StoryObj<typeof meta>;
export const CIDoctor: Story = { name: "CI Doctor", render: () => <DoctorDemo /> };
export const Lint: Story = { render: () => <LintDemo /> };
export const PRBrief: Story = { name: "PR Brief", render: () => <PrBriefDemo /> };
export const Release: Story = { render: () => <ReleaseDemo /> };
export const VisualDiff: Story = { render: () => <VisualDiffDemo /> };
export const SetupForm: Story = { name: "Setup", render: () => <Setup /> };
