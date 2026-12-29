// The server's refusals the console's tests show, as the Go tests record them (ADR 0011): each is
// refusals/<name>.json, written by the Go test that reaches it through the real handler (internal/refusals), and
// checked against the server by make test-go. A test gives one to the fake API by name, such as
//
//   api.stopRefusal = refusals.stopNotRunning;
//
// so a misspelled name doesn't compile. To add one: a refusals.Check in the Go test that reaches it, CF_UPDATE_REFUSALS=1
// go test ./internal/server, and its import here.

import accountExists from "./refusals/accountExists.json";
import accountNamedDefault from "./refusals/accountNamedDefault.json";
import accountRemoveInUse from "./refusals/accountRemoveInUse.json";
import accountRenameInUse from "./refusals/accountRenameInUse.json";
import accountUsageCap from "./refusals/accountUsageCap.json";
import addRepoNotACheckout from "./refusals/addRepoNotACheckout.json";
import addRepoNotOnGitHub from "./refusals/addRepoNotOnGitHub.json";
import capacityTestInUse from "./refusals/capacityTestInUse.json";
import closeBuiltChanged from "./refusals/closeBuiltChanged.json";
import cloudWorkerLimit from "./refusals/cloudWorkerLimit.json";
import defaultModelUnknown from "./refusals/defaultModelUnknown.json";
import dismissNotFinished from "./refusals/dismissNotFinished.json";
import editRepoAnotherCheckout from "./refusals/editRepoAnotherCheckout.json";
import endJobNotWaiting from "./refusals/endJobNotWaiting.json";
import gitHubReposBadCredentials from "./refusals/gitHubReposBadCredentials.json";
import gitHubReposSignedOut from "./refusals/gitHubReposSignedOut.json";
import imageTooLarge from "./refusals/imageTooLarge.json";
import macCapacityTestInUse from "./refusals/macCapacityTestInUse.json";
import mergeNotWaiting from "./refusals/mergeNotWaiting.json";
import mergeReviewBusy from "./refusals/mergeReviewBusy.json";
import nightHoursEqual from "./refusals/nightHoursEqual.json";
import refreshNoConfig from "./refusals/refreshNoConfig.json";
import remoteCertWithoutKey from "./refusals/remoteCertWithoutKey.json";
import remoteNotAHostname from "./refusals/remoteNotAHostname.json";
import remoteRelayNoRelay from "./refusals/remoteRelayNoRelay.json";
import remoteRelaySignedOut from "./refusals/remoteRelaySignedOut.json";
import resumeIssueClosed from "./refusals/resumeIssueClosed.json";
import resumeNotFinished from "./refusals/resumeNotFinished.json";
import reviewClosed from "./refusals/reviewClosed.json";
import setupAccountTwice from "./refusals/setupAccountTwice.json";
import setupNotACheckout from "./refusals/setupNotACheckout.json";
import startBeingStarted from "./refusals/startBeingStarted.json";
import startSignedOut from "./refusals/startSignedOut.json";
import stopNotRunning from "./refusals/stopNotRunning.json";
import terminalFolderMissing from "./refusals/terminalFolderMissing.json";
import workerAddressInvalid from "./refusals/workerAddressInvalid.json";
import workerImplementersOutOfRange from "./refusals/workerImplementersOutOfRange.json";
import workerRemoveWithJobs from "./refusals/workerRemoveWithJobs.json";

// Refusal is what the server answers a refused call: its status and its sentence, {error}.
export interface Refusal {
  status: number;
  error: string;
}

export const refusals = {
  accountExists,
  accountNamedDefault,
  accountRemoveInUse,
  accountRenameInUse,
  accountUsageCap,
  addRepoNotACheckout,
  addRepoNotOnGitHub,
  capacityTestInUse,
  closeBuiltChanged,
  cloudWorkerLimit,
  defaultModelUnknown,
  dismissNotFinished,
  editRepoAnotherCheckout,
  endJobNotWaiting,
  gitHubReposBadCredentials,
  gitHubReposSignedOut,
  imageTooLarge,
  macCapacityTestInUse,
  mergeNotWaiting,
  mergeReviewBusy,
  nightHoursEqual,
  refreshNoConfig,
  remoteCertWithoutKey,
  remoteNotAHostname,
  remoteRelayNoRelay,
  remoteRelaySignedOut,
  resumeIssueClosed,
  resumeNotFinished,
  reviewClosed,
  setupAccountTwice,
  setupNotACheckout,
  startBeingStarted,
  startSignedOut,
  stopNotRunning,
  terminalFolderMissing,
  workerAddressInvalid,
  workerImplementersOutOfRange,
  workerRemoveWithJobs,
} satisfies Record<string, Refusal>;
