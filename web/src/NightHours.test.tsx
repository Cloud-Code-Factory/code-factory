import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import type { NightHours as Hours } from "./api";
import { NightHours } from "./NightHours";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";

// open shows them under a stand-in for Remote access settings, which keeps the hours as last read.
function open(hours?: Hours) {
  window.localStorage.setItem("code-factory.token", FAKE_TOKEN);
  const api = installFakeApi();
  api.remoteAccess = { ...api.remoteAccess, nightHours: hours };
  function Settings() {
    const [saved, setSaved] = useState(hours);
    return <NightHours hours={saved} reload={async () => setSaved(api.remoteAccess.nightHours)} />;
  }
  render(<Settings />);
  return api;
}
const onOff = () => screen.getByRole("switch", { name: "Night hours" });
const from = () => screen.getByLabelText("From");
const to = () => screen.getByLabelText("To");
const save = () => screen.getByRole("button", { name: "Save night hours" });

describe("night hours", () => {
  it("are off with no times, and turning them on fills those in", async () => {
    const api = open();
    expect(onOff()).not.toBeChecked();
    expect(screen.queryByLabelText("From")).not.toBeInTheDocument();
    fireEvent.click(onOff());
    await waitFor(() => expect(onOff()).toBeChecked());
    expect(api.calls.at(-1)).toMatchObject({ method: "POST", path: "/api/night-hours", body: { on: true } });
    expect(from()).toHaveValue("22:00");
    expect(to()).toHaveValue("07:00");
    expect(save()).toBeDisabled();
  });

  it("are changed together with Save, and turned off at once", async () => {
    const api = open({ from: "22:00", to: "07:00" });
    fireEvent.change(from(), { target: { value: "23:30" } });
    fireEvent.change(to(), { target: { value: "06:15" } });
    expect(api.calls).toEqual([]);
    fireEvent.click(save());
    expect(await screen.findByRole("status")).toHaveTextContent("Saved.");
    expect(api.remoteAccess.nightHours).toEqual({ from: "23:30", to: "06:15" });
    fireEvent.click(onOff());
    await waitFor(() => expect(onOff()).not.toBeChecked());
    expect(api.calls.at(-1)!.body).toEqual({ on: false });
    expect(screen.queryByLabelText("From")).not.toBeInTheDocument();
  });

  it("say why equal times are refused, and keep what was typed", async () => {
    const api = open({ from: "22:00", to: "07:00" });
    api.nightHoursRefusal = refusals.nightHoursEqual;
    fireEvent.change(to(), { target: { value: "22:00" } });
    fireEvent.click(save());
    expect(await screen.findByRole("alert")).toHaveTextContent("two different times");
    expect(to()).toHaveValue("22:00");
    expect(api.remoteAccess.nightHours).toEqual({ from: "22:00", to: "07:00" });
  });
});
