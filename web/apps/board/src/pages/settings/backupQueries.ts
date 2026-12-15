import { api } from "@evergenie/sdk-web";
import { queryOptions } from "@tanstack/react-query";

// 整個家的備份現況（DEV-153）：上次備份、這台現有的備份、上一次還原的結果。
export const backupStatusQuery = queryOptions({
  queryKey: ["backup.status"],
  queryFn: () => api.backup.getStatus({}),
  staleTime: 15_000,
});

// 每週的備份掃描（DEV-163）：上一次的報告（還沒掃過是 undefined）與「另一次還在跑」。
export const backupSweepQuery = queryOptions({
  queryKey: ["system.backup_sweep"],
  queryFn: () => api.system.backupSweep({}),
  staleTime: 60_000,
});

// git 備份（DEV-175）：文字與照片影片兩個 repo 的現況、遠端與上一次推的結果、照片的舊紀錄能省多少。
export const backupGitQuery = queryOptions({
  queryKey: ["backup.git_status"],
  queryFn: () => api.backup.gitStatus({}),
  staleTime: 30_000,
});
