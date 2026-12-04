// Backport xtermjs/xterm.js#6200 and #6051 to the ESM bundle shipped in 6.0.0.
// #6200: a modifier alone must preserve the gate used to deduplicate IME input.
// #6051: prefer compositionend's event.data so Windows TSF IMEs (e.g. Microsoft
// Pinyin) that replace the whole textarea value do not truncate or swallow commits.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";

const packageRoot = new URL("../node_modules/@xterm/xterm/", import.meta.url);
const manifest = JSON.parse(readFileSync(new URL("package.json", packageRoot), "utf8"));
let source = readFileSync(new URL(manifest.module, packageRoot), "utf8");
const patches = [
  [
    "_keyDown(e){if(this._keyDownHandled=!1,this._keyDownSeen=!0,",
    `_keyDown(e){
  this._keyDownHandled = false;
  if (![16, 17, 18, 91, 92, 93, 224].includes(e.keyCode) && e.key !== "Meta") {
    this._keyDownSeen = true;
  }
  if (`,
  ],
  [
    'compositionend",()=>this._compositionHelper.compositionend()',
    'compositionend",e=>this._compositionHelper.compositionend(e)',
  ],
  [
    'compositionstart(){this._isComposing=!0,this._compositionPosition.start=this._textarea.value.length,this._compositionView.textContent="",this._dataAlreadySent="",this._compositionView.classList.add("active")}',
    'compositionstart(){this._isComposing=!0,this._compositionPosition.start=this._textarea.value.length,this._compositionView.textContent="",this._dataAlreadySent="",this._compositionEndData=void 0,this._compositionView.classList.add("active")}',
  ],
  [
    "compositionend(){this._finalizeComposition(!0)}",
    'compositionend(t){this._compositionEndData=typeof t?.data=="string"?t.data:void 0,this._finalizeComposition(!0)}',
  ],
  [
    "_finalizeComposition(t){if(this._compositionView.classList.remove(\"active\"),this._isComposing=!1,t){let e={start:this._compositionPosition.start,end:this._compositionPosition.end};this._isSendingComposition=!0,setTimeout(()=>{if(this._isSendingComposition){this._isSendingComposition=!1;let i;e.start+=this._dataAlreadySent.length,this._isComposing?i=this._textarea.value.substring(e.start,this._compositionPosition.start):i=this._textarea.value.substring(e.start),i.length>0&&this._coreService.triggerDataEvent(i,!0)}},0)}",
    "_finalizeComposition(t){if(this._compositionView.classList.remove(\"active\"),this._isComposing=!1,t){let e={start:this._compositionPosition.start,end:this._compositionPosition.end},d=this._compositionEndData;this._isSendingComposition=!0,setTimeout(()=>{if(this._isSendingComposition){this._isSendingComposition=!1;let i;if(d!==void 0)i=d;else{e.start+=this._dataAlreadySent.length,this._isComposing?i=this._textarea.value.substring(e.start,this._compositionPosition.start):i=this._textarea.value.substring(e.start)}i.length>0&&this._coreService.triggerDataEvent(i,!0)}},0)}",
  ],
];
if (manifest.version !== "6.0.0" || patches.some(([from]) => source.split(from).length !== 2)) {
  throw new Error("Review the xterm IME backports when updating @xterm/xterm (upstream #6200, #6051)");
}
for (const [from, to] of patches) source = source.replace(from, to);

const generated = new URL("../.generated/", import.meta.url);
mkdirSync(generated, { recursive: true });
writeFileSync(new URL("xterm.mjs", generated),
  source.replace("//# sourceMappingURL=xterm.mjs.map", ""));
