# fp4run

Boots the Fairphone 4 probe image on the phone and reports what happened, with no keyboard input. One program, no installer; the probe image is built in.

```
fp4run.exe                 run the built-in probe
fp4run.exe -reboot         ... and start Android again afterwards
fp4run.exe -image X.img    boot another image the same way (no timing verdict)
fp4run.exe -extract X.img  write the built-in probe image to a file
```

It needs Google's `adb.exe` and `fastboot.exe` (SDK Platform-Tools): put the `platform-tools` folder next to `fp4run.exe`, have them on `PATH`, or pass `-tools FOLDER`. On Windows the phone also needs a fastboot driver (Google's USB driver, installed as "Android Bootloader Interface").

## What it does

1. Waits for the phone. If it is running Android with USB debugging on, sends it to the bootloader.
2. Checks that it is a Fairphone 4 and that the bootloader is unlocked. If not, it stops without sending anything.
3. Times one plain bootloader restart.
4. Loads the image into RAM with `fastboot boot` and waits for the phone to return to fastboot.
5. Writes `fp4run-report.txt`.

The commands it can send are `adb reboot bootloader`, `fastboot getvar`, `fastboot reboot bootloader`, `fastboot boot` and, with `-reboot`, `fastboot reboot`. It never unlocks, flashes, erases or formats. Unlocking is not automated on purpose: it needs Fairphone's code, a switch in Developer options and a confirmation on the phone's own screen, and it wipes the phone.

## How it knows the outcome

The probe cannot send data back over USB, and the FP4's Android kernel keeps no crash-log memory that could be read afterwards. So the probe makes every outcome take a different time, and the runner measures how long the phone stays away:

| Probe ran for about | Meaning | Exit code |
| --- | --- | --- |
| under 12 s | the image never got going | 5 |
| 46 s | blue panic screen during screen 1 | 6 |
| 76 s | blue panic screen during screen 2 | 6 |
| 106 s | blue panic screen during screen 3 | 6 |
| 137 s | clean run | 0 |
| never comes back | hung: hold Power for 10 to 15 s | 7 |
| anything else | unclear, for example a watchdog reset | 8 |

Other exit codes: 1 usage or tools missing, 2 no phone, 3 bootloader locked, 4 not a Fairphone 4.

The numbers the probe prints (RAM banks, core features) exist only on the phone's screen. The runner tells you whether a run is worth filming.

## Building and testing

`runner/build.sh` runs the tests and builds both programs. The tests drive the whole procedure against a simulated phone on a fake clock (`flow_test.go`), including a locked bootloader, a refused image, every crash timing, a hang, and a phone that restarts into Android.
