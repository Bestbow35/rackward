import type { Drawing } from "./netDrawing";
import { bouygues } from "./netBouygues";
import { free } from "./netFree";
import { orange } from "./netOrange";
import { sfr } from "./netSfr";
import { business } from "./netBusiness";

// These gateways have all the cable targets on the back. A picker thumbnail
// may borrow that side as its front. Each model owns both levels of detail.
export function gateway(d: Drawing): boolean {
  if (d.face==="side" || (d.compact && d.face!=="rear")) return false;
  return orange(d) || business(d) || free(d) || sfr(d) || bouygues(d);
}
