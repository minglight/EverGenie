import { ParentalNotice } from "../../components/ParentalNotice";
import { TasksSection } from "../../components/TasksSection";
import { useParental } from "../../data/parental";
import { t } from "../../i18n/zh-TW";
import { JobsPanel } from "./JobsPanel";

// 任務單 → 排程（/tasks/jobs，REQ-18）：排程也是秘書在做的事，只是有時間表，所以跟任務單放一起。
// 家長鎖上（DEV-182）：排程是秘書的設定，分頁不出現；直接打網址進來只畫「這個家由誰管理」那一行。
export function JobsPage() {
  const parental = useParental();
  return (
    <TasksSection tab="jobs">
      {parental.locked ? (
        <ParentalNotice manager={parental.manager} />
      ) : (
        <>
          <p className="px-1 text-[13px] leading-snug text-muted">{t("jobs.intro")}</p>
          <JobsPanel />
        </>
      )}
    </TasksSection>
  );
}
