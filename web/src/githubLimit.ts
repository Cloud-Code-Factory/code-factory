// limitSays is what the console says while GitHub limits Code Factory's requests: until is when it asks GitHub again, as the
// server gives it, shown in the viewer's time zone.
export const limitSays = (until: string): string => `GitHub is limiting requests for now. Trying again at ${clock(until)}.`;

// clock is a moment as the viewer's clock shows it, such as "3:15 PM".
export const clock = (at: string): string => new Date(at).toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
