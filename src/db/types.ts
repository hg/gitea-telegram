export const enum NotificationStatus {
  Unread = 1,
  Read = 2,
  Pinned = 3,
}

// См. исходники gitea, файл models/issues/comment.go
export const enum CommentType {
  // 0 Plain comment, can be associated with a commit (CommitID > 0) and a line (LineNum > 0)
  Comment,
  Reopen, // 1
  Close, // 2

  // 3 References.
  IssueRef,
  // 4 Reference from a commit (not part of a pull request)
  CommitRef,
  // 5 Reference from a comment
  CommentRef,
  // 6 Reference from a pull request
  PullRef,
  // 7 Labels changed
  Label,
  // 8 Milestone changed
  Milestone,
  // 9 Assignees changed
  Assignees,
  // 10 Change Title
  ChangeTitle,
  // 11 Delete Branch
  DeleteBranch,
  // 12 Start a stopwatch for time tracking
  StartTracking,
  // 13 Stop a stopwatch for time tracking
  StopTracking,
  // 14 Add time manual for time tracking
  AddTimeManual,
  // 15 Cancel a stopwatch for time tracking
  CancelTracking,
  // 16 Added a due date
  AddedDeadline,
  // 17 Modified the due date
  ModifiedDeadline,
  // 18 Removed a due date
  RemovedDeadline,
  // 19 Dependency added
  AddDependency,
  // 20 Dependency removed
  RemoveDependency,
  // 21 Comment a line of code
  Code,
  // 22 Reviews a pull request by giving general feedback
  Review,
  // 23 Lock an issue, giving only collaborators access
  Lock,
  // 24 Unlocks a previously locked issue
  Unlock,
  // 25 Change pull request's target branch
  ChangeTargetBranch,
  // 26 Delete time manual for time tracking
  DeleteTimeManual,
  // 27 add or remove Request from one
  ReviewRequest,
  // 28 merge pull request
  MergePull,
  // 29 push to PR head branch
  PullRequestPush,
  // 30 Project changed
  Project,
  // 31 Project board changed
  ProjectBoard,
  // 32 Dismiss Review
  DismissReview,
  // 33 Change issue ref
  ChangeIssueRef,
  // 34 pr was scheduled to auto merge when checks succeed
  PRScheduledToAutoMerge,
  // 35 pr was un scheduled to auto merge when checks succeed
  PRUnScheduledToAutoMerge,
}
