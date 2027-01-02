import { isGear, type GearPreset } from "../gear";
import type { FaceProps } from "../RackFace";
import { Artwork } from "./SocketArt";
import { onFace, type FaceName, type Plan } from "./plan";
import { chassisPlan, hasChassis, type ChassisState } from "./chassis";
import { network } from "./network";
import { compute } from "./compute";
import { storage } from "./storage";
import { facilities } from "./facilities";

// Unknown, owner-made and NetBox-only models keep their own layout. A diagram
// may add artwork, never remove, duplicate or manufacture a socket.
export function planFor(p: GearPreset, face: FaceName, compact=false, state?: ChassisState): Plan | undefined {
  const g=p.gear;
  if(g.panel || g.own || /^(my|nb)\//.test(g.id) || (face!=="front" && !p.faces[face]))return;
  // The four-tray drawing is of this one product; other shelves for boards are plain.
  const plain = g.kind==="shelf" && g.id!=="uctronics-pi-rack-1u";
  const design = plain ? facilities : g.category==="network" ? network :
    g.category==="servers"||g.category==="storage" ? storage :
    g.category==="boards"||g.category==="computers"||g.category==="console" ? compute : facilities;
  const plan=hasChassis(g.id) ? chassisPlan(p,face,compact,state) : design(p,face,compact,state?.item?.panel_id);
  if(!plan)return;
  const keys=new Set(onFace(p,face).map(s=>s.key));
  if(keys.size!==plan.holes.length || plan.holes.some(h=>!keys.delete(h.socket.key)))return;
  return plan;
}

export function rackDrawing(props:FaceProps,face:FaceName) {
  const {item,preset,live}=props;
  if(!isGear(preset)||props.slim||live?.faceplate?.override?.layout||item.device_id&&live&&item.device_id!==live.device_id)return null;
  const plan=planFor(preset,face,false,props);
  if(!plan)return null;
  return <Artwork plan={plan} preset={preset} live={live} itemId={item.id} selected={props.selected} plugs={props.plugs} onPort={props.onPort}/>;
}
