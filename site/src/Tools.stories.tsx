import type { Meta, StoryObj } from "@storybook/react-vite";
import { DoctorDemo } from "./components/DoctorDemo";
import { LintDemo } from "./components/LintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { LicenseDemo } from "./components/LicenseDemo";
import { ProveDemo } from "./components/ProveDemo";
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
// Verification fixture for the PR preview. These styles are scoped to this story.
export const Lint: Story = {
  render: () => (
    <>
      <style>{`
        .lint-verdict strong[data-pass=false] {
          background: #a01b32;
          color: #fff;
          border-radius: 999px;
        }
      `}</style>
      <LintDemo />
    </>
  ),
};

export const LintPassed: Story = {
  render: () => <LintDemo />,
  play: ({ canvasElement }) => {
    for (const input of canvasElement.querySelectorAll<HTMLInputElement>(".lint-fixes input")) {
      if (!input.checked) input.click();
    }
  },
};
export const PRBrief: Story = { name: "PR Brief", render: () => <PrBriefDemo /> };
export const Prove: Story = { render: () => <ProveDemo /> };
export const License: Story = { render: () => <LicenseDemo /> };
export const Release: Story = { render: () => <ReleaseDemo /> };
export const VisualDiff: Story = { render: () => <VisualDiffDemo /> };
export const SetupForm: Story = { name: "Setup", render: () => <Setup /> };
