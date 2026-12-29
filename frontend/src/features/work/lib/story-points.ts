/** The API takes 0-999; people pick from this scale. */
const SCALE = [1, 2, 3, 5, 8, 13, 21];

type Translate = (key: string) => string;

/** The step whose name a value gets: the next one up, 21 above the scale. */
export function pointStep(points: number): number {
  return SCALE.find((step) => points <= step) ?? 21;
}

/** "Medium" for 5: a number alone does not say how big the work is. */
export function pointSize(points: number, t: Translate): string {
  return t(`work.tasks.points.size_${pointStep(points)}`);
}

/** The scale for a select, with a current value that is not on it first. */
export function pointOptions(current: string, t: Translate) {
  const scale = SCALE.map(String);
  return (
    !current || scale.includes(current) ? scale : [current, ...scale]
  ).map((value) => ({
    value,
    label: `${value} · ${pointSize(Number(value), t)}`,
  }));
}
