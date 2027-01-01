import type { ReactNode } from "react";
import type { GearPreset, Socket } from "../gear";

export type FaceName = "front" | "rear" | "side";
export interface Hole {
  socket: Socket;
  x: number; y: number; w: number; h: number; // top left, in the same units as the art
  turn?: 0 | 90 | 180 | 270;
  label?: boolean; // false if the art already includes the port number
}
export interface Plan {
  showContacts?: boolean; // retain the RJ45 pins and SFP rails on a small port bank
  w: number; h: number;
  art: ReactNode; // SVG children, no outer svg
  holes: Hole[];
}
export type Designer = (preset: GearPreset, face: FaceName, compact: boolean) => Plan | undefined;
export const onFace = (p: GearPreset, face: FaceName): Socket[] =>
  p.faces[face]?.lines.flatMap(line => line.flatMap(b => b.ports)) ?? [];
