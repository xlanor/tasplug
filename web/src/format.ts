const decimals = (digits: number) => new Intl.NumberFormat(undefined, { maximumFractionDigits: digits });
const whole = decimals(0);
const tenth = decimals(1);
const hundredth = decimals(2);
const thousandth = decimals(3);

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const precise = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
const date = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });
const moment = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

const toDate = (seconds: number) => new Date(seconds * 1000);

export const watts = (value: number) => `${(value < 10 ? tenth : whole).format(value)} W`;
export const kwh = (value: number) => `${(value < 1 ? thousandth : hundredth).format(value)} kWh`;
export const volts = (value: number) => `${whole.format(value)} V`;
export const amps = (value: number) => `${hundredth.format(value)} A`;
export const share = (value: number) => hundredth.format(value);
export const signal = (dbm: number) => `${dbm >= -60 ? "Good" : dbm >= -72 ? "Fair" : "Weak"}, ${dbm} dBm`;

export function duration(seconds: number) {
  const days = Math.floor(seconds / 86_400);
  const hours = Math.floor((seconds % 86_400) / 3_600);
  const minutes = Math.floor((seconds % 3_600) / 60);
  if (days) return `${days} d ${hours} h`;
  return hours ? `${hours} h ${minutes} min` : `${minutes} min`;
}

export const voltAmps = (value: number) => `${whole.format(value)} VA`;
export const reactive = (value: number) => `${whole.format(value)} var`;
export const plain = (value: number) => thousandth.format(value);
export const atTime = (seconds: number) => clock.format(toDate(seconds));
export const atSecond = (seconds: number) => precise.format(toDate(seconds));
export const atDate = (seconds: number) => date.format(toDate(seconds));
export const atMoment = (seconds: number) => moment.format(toDate(seconds));
