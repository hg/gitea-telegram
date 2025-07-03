import { pool } from "./pool";

export interface FindIssueResult {
  readonly id: number;
  readonly owner_name: string;
  readonly project: string;
  readonly index: number;
  readonly name: string;
}

const sqlFindIssue = `
    SELECT issue.id,
           issue.name,
           issue.index,
           repository.owner_name,
           repository.name AS project
    FROM issue
             JOIN repository ON repository.id = issue.repo_id
    WHERE issue.id = $1
`;

export async function findIssue(
  issueId: number
): Promise<FindIssueResult | undefined> {
  const { rows } = await pool.query<FindIssueResult>(sqlFindIssue, [issueId]);
  return rows[0];
}
