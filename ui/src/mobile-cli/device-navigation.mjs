export function deviceSender() {
  const ios = window.webkit?.messageHandlers?.cageDevices;
  if (ios) return message => ios.postMessage(message);
  const android = window.CageDevices;
  if (android?.postMessage) return message => android.postMessage(JSON.stringify(message));
}

export function deviceCommand(action, fields) {
  const send = deviceSender();
  if (!send) return false;
  send({ action, ...fields });
  return true;
}

// Light feedback on supported phones; the native shells ignore unknown styles.
export function haptic(style = "light") {
  return deviceCommand("haptic", { style });
}
