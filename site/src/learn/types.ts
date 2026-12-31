import type { illustrations } from "../components/Icons";
import type { Block } from "../docs";

export type Article = {
  slug: string;
  title: string;
  summary: string;
  tool: keyof typeof illustrations;
  searchTitle?: string;
  byline?: string;
  card?: { title: string; takeaway: string; image: string };
  essay?: { author: string; cover: string; coverAlt: string; share: string; intro: Block[] };
  sections: { title: string; blocks: Block[] }[];
};
