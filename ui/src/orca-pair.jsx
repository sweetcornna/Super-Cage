import React, { useEffect, useState } from "react";
import { Check, Copy, LoaderCircle, RefreshCw } from "lucide-react";
import { writeClipboard } from "./api";
import { Modal } from "./modal";
import "./segmented.css";
import "./orca-pair.css";

const devices = {
  desktop: ["电脑", "在 Orca 中打开 Settings → Remote Orca Servers → Add Server，粘贴这个链接。"],
  mobile: ["手机", "用 Orca Mobile 扫码或粘贴链接。客机和手机须在同一个 Tailscale 网络。"],
};

export function OrcaPairModal({ onClose, store }) {
  const [device, setDevice] = useState("desktop");
  const [loading, setLoading] = useState(true);
  const [offer, setOffer] = useState(null);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const load = async (rotate = false) => {
    setLoading(true);
    setError("");
    setCopied(false);
    try {
      setOffer(await store.pair({ mobile: device === "mobile", rotate }));
    } catch (failure) {
      setOffer(null);
      setError(failure.message);
    } finally {
      setLoading(false);
    }
  };
  useEffect(() => { void load(); }, [device]);
  const copy = async () => {
    try {
      await writeClipboard(offer.pairing_url);
      setCopied(true);
    } catch {
      setError("复制失败，请手动选中配对链接复制");
    }
  };
  return (
    <Modal title="Orca Server 配对连接" onClose={onClose} footer={<>
      <button type="button" disabled={loading} title="作废未使用的旧配对码" onClick={() => void load(true)}><RefreshCw size={14} />换一个配对码</button>
      <button type="button" className="primary" disabled={loading || !offer?.pairing_url} onClick={copy}>
        {copied ? <Check size={14} /> : <Copy size={14} />}{copied ? "已复制" : "复制链接"}
      </button>
    </>}>
      <div className="modal-body orca-pair">
        <div className="segmented" role="tablist" aria-label="配对设备类型">
          {Object.entries(devices).map(([id, [name]]) => <button key={id} type="button" role="tab" aria-selected={device === id}
            className={device === id ? "selected" : ""} disabled={loading} onClick={() => setDevice(id)}>{name}</button>)}
        </div>
        <p>{devices[device][1]}{device === "desktop" && (store.bind_mode === "tailscale" ? "客机和电脑须在同一个 Tailscale 网络。" : "使用期间保持 Super Cage 解锁。")}</p>
        {error && <div className="error-message" role="alert">{error}</div>}
        {loading ? <p role="status"><LoaderCircle size={14} className="spin" /> 正在生成配对码…</p> : offer?.pairing_url && <>
          {offer.qr && <pre className="orca-pair-qr" aria-label="Orca Mobile 配对二维码">{offer.qr}</pre>}
          <input type="text" readOnly value={offer.pairing_url} aria-label="Orca 配对链接" onFocus={(event) => event.target.select()} />
          {offer.endpoint && <small>目标地址 <code>{offer.endpoint}</code></small>}
        </>}
      </div>
    </Modal>
  );
}
