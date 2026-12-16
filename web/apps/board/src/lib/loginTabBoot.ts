import { captureLoginTab } from "@evergenie/sdk-web";

// main.tsx 第二個 import 這支：路由建立、讀網址之前，先把登入導回來帶的分頁鑰匙收進這個分頁（DEV-178）。
captureLoginTab();
