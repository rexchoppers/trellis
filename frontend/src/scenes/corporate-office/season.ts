// Up from 1 December until New Year takes over, by this computer's clock.
export function christmas(now = new Date()) {
  return now.getMonth() === 11 && now.getDate() <= 30;
}

// New Year's Eve to 2 January.
export function newYear(now = new Date()) {
  const month = now.getMonth();
  return (month === 11 && now.getDate() === 31) || (month === 0 && now.getDate() <= 2);
}
