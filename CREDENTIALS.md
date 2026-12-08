# 三个必需参数的获取方法

> 实测验证：`uid` **不需要**（用假值 `BOGUS-UID-12345` 也能出 240 帧）。
> 真正必需的是 **devId / localKey / password**。

| 参数 | 当前值 | 必需 | 来源 |
|---|---|---|---|
| `dev-id` | `<YOUR_DEVICE_ID>` | ✅ | 涂鸦 API / App 本地 |
| `local-key` | `<YOUR_LOCAL_KEY>` | ✅ | 涂鸦 API / App 本地 |
| `password` | `<YOUR_P2P_PASSWORD>` | ✅ | 涂鸦 API / App 本地 |
| `uid` | `<YOUR_UID>` | ❌ | 随便填 |

**验证方式（我的实测）：**

| 测试 | 结果 |
|---|---|
| 假 `uid` | ✅ 240 帧，正常 |
| 错 `password` | ❌ 登录被拒，0 帧 |
| 错 `localKey` | ❌ 6668 协商立刻 EOF |
| 错 `devId` | ❌ 设备不回 answer |

---

## 一、devId 和 localKey

**这两个在同一个 API 返回里，一次调用全拿到。**

```
POST https://a1.tuyacn.com/api.json
```

**请求参数：**

```python
{
  "a": "m.life.my.group.device.list",
  "v": "2.2",
  "clientId": app_id,
  "os": "Android",
  "appVersion": "11.16.5",
  "channel": "sdk",
  "osSystem": "11",
  "sdkVersion": "6.2.0",
  "deviceCoreVersion": "6.2.0",
  "platform": "Pixel 5",
  "timeZoneId": "Asia/Shanghai",
  "cp": "gzip",
  "nd": "1",
  "lang": "zh_CN",
  "ttid": "android",
  "et": "3",
  "chKey": ch_key,
  "deviceId": device_fingerprint,
  "time": str(int(time.time())),
  "requestId": uuid4(),
  "postData": encrypt({"gid": gid}),
  "sid": sid,
  "sign": sign(...),
}
```

**响应（解密后）：**

```json
{
  "devices": [{
    "devId": "<YOUR_DEVICE_ID>",
    "localKey": "<YOUR_LOCAL_KEY>",
    "secKey": "ndx7Oq&JIahN2bvY",
    "name": "看护器",
    "ip": "192.168.1.100"
  }]
}
```

**`gid` 来自另一个 API：**

```python
{"a": "m.life.home.space.list", "v": "1.0", "postData": encrypt({})}
# → {"gid": 259681719}
```

**⚠️ 关键：`COMPOSITE_KEY` 里的 cert 必须带冒号**

```python
COMPOSITE_KEY = f"{package}_{cert_sha256}_{embedded_key}_{app_secret}"
#                    ↑ 带冒号的完整 SHA256 指纹
```

**如果去掉冒号，password 会算错，API 返回 `DECODE_ERROR`。**

---

## 二、password（P2P 密码）

**来自独立的 API：**

```python
{
  "a": "smartlife.m.rtc.config.get",
  "v": "1.0",
  "postData": encrypt({"devId": dev_id}),
  ...
}
```

**响应里找 `p2pConfig.password`（字段名可能是 `password` / `p2pPassword` / `p2p_config.password`）。**

**当前值：`<YOUR_P2P_PASSWORD>`（8 位十六进制）。**

---

## 三、这些 API 的前提：sid 和 ecode

**上面的 API 都需要 `sid`（会话令牌）和 `ecode`（加密密钥种子）。这两个**只能从运行中的 App 或 App 的本地存储拿**——涂鸦的登录流程我们没打通。**

### 3.1 sid —— MITM 抓 App 自己的请求

```bash
# 装 CA 到系统信任区（目录必须有 x 位）
adb shell "cp -r /system/etc/security/cacerts /data/local/tmp/cacerts"
adb shell "chmod 755 /data/local/tmp/cacerts; chmod 644 /data/local/tmp/cacerts/*"
# <hash> = openssl x509 -subject_hash_old -in ca.pem
adb push mitmproxy-ca-cert.pem /data/local/tmp/cacerts/<hash>.0
adb shell "mount --bind /data/local/tmp/cacerts /system/etc/security/cacerts"

# 设代理
adb shell "settings put global http_proxy 10.0.2.2:8888"

# mitmdump 抓包，在 POST 参数里找 sid
```

### 3.2 ecode —— hook libthing_security.so

```c
// hook libthing_security.so + 0x9e10 的 getEncryptoKey(requestId, ecode)
const char* sb = (*env)->GetStringUTFChars(env, arg2);  // ← ecode
```

**⚠️ `ecode` 会轮换。`sid` 能活几天，`ecode` 可能几小时就失效。**

**失效表现：HTTP 200，但响应体是 `{"success": false, "errorCode": "DECODE_ERROR"}`。**

---

## 四、直接从 App 本地存储读（实测结果）

**root 后实测：3 个参数里 **2 个能直接读到**，`localKey` 读不到。**

### ✅ 4.1 devId 和 password —— 明文可读

**文件：`/data/data/com.dw.btime/shared_prefs/ipc_sharePreference.xml`**

```bash
adb root
adb shell "cat /data/data/com.dw.btime/shared_prefs/ipc_sharePreference.xml"
```

**里面是涂鸦 IPC SDK 的配置 JSON，包含：**

```json
"password":"<YOUR_P2P_PASSWORD>"
"devId":"<YOUR_DEVICE_ID>"
"uid":"<YOUR_UID>"
"vedioClarity":4
"p2pSpecifiedType":4
"transmission":"kcp"
```

**提取命令：**

```bash
adb shell "cat /data/data/com.dw.btime/shared_prefs/ipc_sharePreference.xml" \
  | grep -oE '&quot;password&quot;:&quot;[^&]*' | head -1 | sed 's/.*&quot;//'
# → <YOUR_P2P_PASSWORD>

adb shell "cat /data/data/com.dw.btime/shared_prefs/ipc_sharePreference.xml" \
  | grep -oE '&quot;devId&quot;:&quot;[^&]*' | head -1 | sed 's/.*&quot;//'
# → <YOUR_DEVICE_ID>
```

**这个文件里还有当前的 `aesKey` / `iceUfrag` / `icePassword` / `sessionId`，但那是 App 自己会话的，会过期，不要用。**

### ❌ 4.2 localKey —— 加密存储，读不到

**实测过程：**

```bash
# 全目录搜明文
adb shell "grep -rl '<YOUR_LOCAL_KEY>' /data/data/com.dw.btime/"     # → 无

# 涂鸦 SDK 的 MMKV
adb shell "ls /data/data/com.dw.btime/files/thingmmkv/"
#   Login_user_main / Login_user_other / MMMANAGER_THING_KV_1
#   preferences_global_key<YOUR_UID>  ← 131KB，最大的
```

**熵分析结果：**

| 文件 | 熵 | 状态 |
|---|---|---|
| `MMMANAGER_THING_KV_1` | 0.21 | 空 |
| `Login_user_main` | 0.91 | 空 |
| **`preferences_global_key<YOUR_UID>`** | **8.00** | **完全加密** |

**熵 8.00 = 密文。设备列表（含 `localKey`）在加密的 MMKV 里，密钥在 native 库里。**

### 4.3 结论

| 参数 | 本地可读 |
|---|---|
| `devId` | ✅ 明文 |
| `password` | ✅ 明文 |
| `localKey` | ❌ **加密** |

**所以 `localKey` 只有两条路：**

1. **涂鸦云 API**（需要 `sid` + `ecode`，见第三节）
2. **hook `libThingP2PSDK.so` 或账号 SDK，运行时读**（开发阶段可用，最终方案不该依赖）

---

## 五、局域网发现（拿不到）

**试过涂鸦的 UDP 6666/6667 广播发现，这台摄像头不响应：**

```
UDP 6666: 0 个响应
UDP 6667: 0 个响应
```

**所以 devId 只能从云或 App 拿。**

---

## 六、完整获取流程（一次性）

```bash
# 1. 从 App 拿 sid / ecode（MITM + hook，见第三节）
SID="ay179272U7480473Uj0WLKG3ec4785e1b8ff0c4e34b455dc634e16b5"
ECODE="y7y27121229Ua927"

# 2. 调 API 拿 gid
GID=$(调 m.life.home.space.list)

# 3. 调 API 拿设备列表
curl ... -d "a=m.life.my.group.device.list&postData=...&sid=$SID&sign=..."
# → devId + localKey

# 4. 调 API 拿 P2P 密码
curl ... -d "a=smartlife.m.rtc.config.get&postData=...&sid=$SID&sign=..."
# → password

# 5. 之后就不再需要云了
./qbb-grabber --dev-id <devId> --local-key <localKey> --password <password>
```

**拿到这三个值之后，取流全程不需要 App、不需要云、不需要 MQTT。**

---

## 七、参数失效条件

| 参数 | 什么时候变 | 怎么重新拿 |
|---|---|---|
| `devId` | 设备重新配网 | 重调设备列表 API |
| `localKey` | **设备重新配网** | 同上 |
| `password` | **设备重新配网** | 重调 RTC config API |
| `sid` | 约 1 天 | 重新 MITM 抓 App |
| `ecode` | 几小时 | 重新 hook |

**只要摄像头不重新配网，三个参数就永久有效。**

---

## 八、备注：这算不算「依赖云 API」

**用户约束是「不接受云 API **拿流**」——指的是从涂鸦云的 RTSP/FLV 接口取视频。**

**这里的云 API 只用于**一次性读取设备凭据**（devId/localKey/password）。**

**取流本身是局域网 P2P 直连，全程不经过任何服务器。**

**如果你要求连凭据也不能碰云，那就只能从 App 本地存储读（第四节）——那要求 App 至少被安装并登录过一次。**
