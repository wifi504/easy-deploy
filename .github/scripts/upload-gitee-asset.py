import os
import sys
import time
from contextlib import closing
from pathlib import Path

import pycurl


def main():
    url, filename, timeout, attempt = sys.argv[1:]
    label = f"[{Path(filename).name} 第 {attempt} 次]"
    last_log = time.monotonic()
    waiting = False

    def progress(_download_total, _downloaded, total, uploaded):
        nonlocal last_log, waiting
        now = time.monotonic()
        complete = total > 0 and uploaded >= total
        if (complete and not waiting) or now - last_log >= 5:
            size = str(total) if total > 0 else "待确定"
            percent = f"（{uploaded / total:.1%}）" if total > 0 else ""
            state = "，正在等待 Gitee 响应" if complete else ""
            print(f"{label} 已上传 {uploaded} / {size} B{percent}{state}", flush=True)
            last_log = now
        waiting = complete
        return 0

    with closing(pycurl.Curl()) as transfer:
        transfer.setopt(pycurl.URL, url)
        transfer.setopt(pycurl.HTTP_VERSION, pycurl.CURL_HTTP_VERSION_1_1)
        transfer.setopt(pycurl.HTTPHEADER, ["Expect:"])
        transfer.setopt(pycurl.CONNECTTIMEOUT, 15)
        transfer.setopt(pycurl.TIMEOUT, int(timeout))
        transfer.setopt(pycurl.HTTPPOST, [
            ("access_token", os.environ["GITEE_RELEASE_TOKEN"]),
            ("file", (pycurl.FORM_FILE, filename)),
        ])
        transfer.setopt(pycurl.WRITEFUNCTION, len)
        transfer.setopt(pycurl.NOPROGRESS, False)
        transfer.setopt(pycurl.XFERINFOFUNCTION, progress)
        try:
            transfer.perform()
        except pycurl.error as error:
            print(f"{label} 上传请求失败（libcurl {error.args[0]}）", file=sys.stderr)
            return 1
        status = transfer.getinfo(pycurl.RESPONSE_CODE)
        print(f"{label} Gitee HTTP {status}", flush=True)
        return 0 if 200 <= status < 300 else 1


if __name__ == "__main__":
    raise SystemExit(main())
