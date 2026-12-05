// Authored comparison facts and the smaller index used to filter and sort them.

export type Tone = "good" | "warn" | "neutral" | "off";

// Linearizes the 2-axis tone system as good < warn < neutral < off.
export const TONE_RANK: Record<Tone, number> = {
  good: 0,
  warn: 1,
  neutral: 2,
  off: 3,
};

export interface CellValue {
  text: string;
  tone: Tone;
  href: string;
  note?: string;
}

export type Cell = CellValue | { items: CellValue[] };

export interface ToolColumn {
  name: string;
  href: string | null;
  highlight?: boolean;
  // Lifecycle caveat shown as a hover marker beside the tool name in the
  // header. Server-rendered only: left out of the tools data attribute.
  notice?: string;
  cells: Record<string, Cell>;
}

interface CellIndex {
  texts: string[];
  rank: number;
}

export interface ToolIndex {
  name: string;
  stars: number | null;
  cells: Record<string, CellIndex>;
}

// Tool columns hidden in the default view: raw NixOS primitives + nixos-infect; nixos-anywhere stays visible as the maintained bootstrap representative.
export const DEFAULT_HIDDEN_TOOL_NAMES: readonly string[] = [
  "nixos-rebuild",
  "nixos-install",
  "system.autoUpgrade",
  "nixos-infect",
];

// Each item can match a filter; the best (lowest) tone ranks the whole cell.
export function indexCell(cell: Cell): CellIndex {
  const values = "items" in cell ? cell.items : [cell];
  return {
    texts: values.map(({ text }) => text),
    rank: Math.min(...values.map(({ tone }) => TONE_RANK[tone])),
  };
}

// Typed read of a JSON payload embedded in a data attribute. Keeps `any` out
// of the call sites; the payload is server-rendered by this same component.
export function parseJson<T>(raw: string | undefined, label: string): T {
  if (!raw) throw new Error(`missing ${label} data attribute`);
  const parsed: unknown = JSON.parse(raw);
  return parsed as T;
}
