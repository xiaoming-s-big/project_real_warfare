package logic

import (
	"context"
	"errors"
	"grpc-common/ucenter/types/register"
	"mscoin-common/tools"
	"time"
	"ucenter/internal/domain"
	"ucenter/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

const RegisterCachekey = "REGISTER::"

type RegisterLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
	CaptchaDomain *domain.CaptchaDomain
}

func NewRegisterLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RegisterLogic {
	return &RegisterLogic{
		ctx:           ctx,
		svcCtx:        svcCtx,
		Logger:        logx.WithContext(ctx),
		CaptchaDomain: domain.NewCaptchaDomain(),
	}
}

// RegisterByPhone
//func (l *RegisterLogic) RegisterByPhone(in *register.RegReq) (*register.RegRes, error) {
//	// todo: add your logic here and delete this line
//	// 先校验人机是否通过
//	logx.Infof("l.svcCtx = %p", l.svcCtx)
//
//	isVerify := l.CaptchaDomain.Verify(
//		in.Captcha.Server,
//		l.svcCtx.Config.Captcha.Vid,
//		l.svcCtx.Config.Captcha.Key,
//		in.Captcha.Token,
//		2,
//		in.Ip)
//	if !isVerify {
//		return nil, errors.New("人机校验不通过")
//	}
//	return &register.RegRes{}, nil
//}

func (l *RegisterLogic) RegisterByPhone(in *register.RegReq) (*register.RegRes, error) {
	logx.Infof("l.svcCtx = %p", l.svcCtx)

	// ✅ 增加判空！
	//if in.Captcha == nil {
	//	return nil, errors.New("缺少人机验证参数Captcha")
	//}

	isVerify := l.CaptchaDomain.Verify(
		in.Captcha.Server,
		l.svcCtx.Config.Captcha.Vid,
		l.svcCtx.Config.Captcha.Key,
		in.Captcha.Token,
		2,
		in.Ip)
	if !isVerify {
		return nil, errors.New("人机校验不通过")
	}
	return &register.RegRes{}, nil
}

func (l *RegisterLogic) SendCode(req *register.CodeReq) (*register.NoRes, error) {
	//* 收到手机号和国家标识
	//* 生成验证码
	//* 根据对应的国家和手机号调用对应的短信平台发送验证码
	//* 将验证码存入redis，过期时间5分钟
	//* 返回成功
	code := tools.Rand4Num()
	//假设调用短信平台发送验证码
	go func() {
		logx.Info("调用短信平台发送验证码成功")
	}()
	logx.Infof("验证码为： %s \n", code)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()
	err := l.svcCtx.Cache.SetWithExpireCtx(ctx, RegisterCachekey+req.Phone, code, 15*time.Minute)
	if err != nil {
		return nil, errors.New("验证码失败")
	}
	return &register.NoRes{}, nil
}
