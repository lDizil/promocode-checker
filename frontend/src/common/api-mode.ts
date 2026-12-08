export const isMockApi = import.meta.env.VITE_API_MOCKS === 'on'

export const apiFeatures = {
  feedback: isMockApi,
  submissions: isMockApi,
} as const
