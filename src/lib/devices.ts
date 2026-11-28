import { Devices } from "../../api/host.go";
import type { DeviceList } from "./types";
import { logFailure } from "./service";

export interface DeviceTarget {
  setList: (value: DeviceList) => void;
  setLoaded: (value: boolean) => void;
  setError: (value: string) => void;
  setLoading: (value: boolean) => void;
}

export const emptyDevices: DeviceList = { hosts: [], devices: [] };

export async function loadDevices(target: DeviceTarget) {
  target.setLoading(true);
  target.setError("");
  try {
    target.setList(await Devices());
    target.setLoaded(true);
  } catch (e) {
    logFailure("device listing failed", e);
    target.setError(e instanceof Error ? e.message : String(e));
  } finally {
    target.setLoading(false);
  }
}
