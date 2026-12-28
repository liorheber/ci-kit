import type { illustrations } from "../components/Icons";
import type { Block } from "../docs";

export type Article = {
  slug: string;
  title: string;
  summary: string;
  tool: keyof typeof illustrations;
  sections: { title: string; blocks: Block[] }[];
};
