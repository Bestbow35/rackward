// A faceplate's look from the server ("silver screen right"): the finish colour
// of the real front, whether it is a desktop box or a rack unit, a display at
// the left, and where the ports sit (decision 0083).

export interface FrontLook {
  finish: string;
  /** A light front, with dark lettering. */
  light: boolean;
  desk: boolean;
  screen: boolean;
  align: "left" | "center" | "right";
}

const light = new Set(["silver", "white", "beige", "grey"]);

export function frontLook(look: string | undefined): FrontLook | null {
  const [finish, ...words] = (look ?? "").split(/\s+/).filter(Boolean);
  if (!finish) return null;
  return {
    finish,
    light: light.has(finish),
    desk: words.includes("desk"),
    screen: words.includes("screen"),
    align: words.includes("right") ? "right" : words.includes("center") ? "center" : "left",
  };
}
