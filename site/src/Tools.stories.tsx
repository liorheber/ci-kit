import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";
import { DoctorDemo } from "./components/DoctorDemo";
import { LintDemo } from "./components/LintDemo";
import { PrBriefDemo } from "./components/PrBriefDemo";
import { LicenseDemo } from "./components/LicenseDemo";
import { TestCheckDemo } from "./components/TestCheckDemo";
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
export const PRBriefChecklist: Story = {
  name: "PR Brief checklist",
  render: PRBrief.render,
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByText("Why / How and checklist"));
    const [first] = canvas.getAllByRole("checkbox");
    await userEvent.click(first);
    await expect(first).toBeChecked();
  },
};
export const Prove: Story = { render: () => <ProveDemo /> };
export const TestCheck: Story = { render: () => <TestCheckDemo /> };
export const License: Story = { render: () => <LicenseDemo /> };
export const Release: Story = { render: () => <ReleaseDemo /> };
export const VisualDiff: Story = { render: () => <VisualDiffDemo /> };
export const VisualDiffOrderTotal: Story = {
  render: VisualDiff.render,
  play: async ({ canvas, userEvent }) => {
    const total = canvas.getByRole("button", { name: /Order total/ });
    await userEvent.click(total);
    await expect(total).toHaveAttribute("aria-pressed", "true");
    await expect(canvas.getByRole("button", { name: /Pay now button/ })).toHaveAttribute("aria-pressed", "false");
  },
};
export const SetupForm: Story = { name: "Setup", render: () => <Setup /> };
