#ifndef WB_CONTROLS_H
#define WB_CONTROLS_H
enum {
    WBLaunch = 101, WBAddress, WBModel, WBConnect, WBConfig, WBShare, WBFolder,
    WBTest, WBUpdate, WBAsk, WBOnce, WBAlways, WBModelPicker, WBFixModel,
    WBGeminiAddress, WBGeminiModel, WBPrompt, WBGeminiPrompt, WBSources, WBRefresh
};
void wbRun(const char *);
void wbFailure(void);
void wbClose(void);
void wbAlert(const char *);
int wbApprove(const char *);
int wbConfirm(const char *, const char *, const char *);
int wbProfile(void);
int wbCopy(const char *);
void wbRender(const char *);
void wbLaunch(int, int);
void wbFolder(void);
#endif
