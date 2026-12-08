import symbol from "../assets/sonoryx-symbol.svg?no-inline";
import logo from "../../../../assets/desktop/logo.png?no-inline";

// The application logo of the desktop lobby and the brand mark of its title bars.
export const applicationLogo = logo;
export const webVersion = document.querySelector<HTMLMetaElement>('meta[name="sonoryx-web-version"]')?.content ?? "";

export function BrandMark() {
  return <span className="brand-mark"><img src={symbol} alt="" /></span>;
}

export function VoiceMark() {
  return <img src={symbol} alt="" />;
}
